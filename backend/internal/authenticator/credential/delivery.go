package credential

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/dbx"
)

func (p *Service) enqueueMail(ctx context.Context, tx *sql.Tx, op, account uuid.UUID, emailVersion uint64, kind, recipient string, reference uuid.UUID, secret string) error {
	id := uuid.New()
	var sealed []byte
	var err error
	if secret != "" {
		sealed, err = p.cipher.Seal("mail/"+id.String(), secret)
		if err != nil {
			return err
		}
	}
	var action, challenge uuid.UUID
	var version any
	if account != uuid.Nil {
		version = emailVersion
	}
	if kind == "credential_action" {
		action = reference
	}
	if kind == "verify_address" {
		challenge = reference
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO mail_delivery (id,operation_id,kind,account_id,recipient,expected_email_version,action_id,challenge_id,
		template_key,secret_envelope,state,created_at,next_attempt_at) VALUES (?,?,?,?,?,?,?,?,?,?,'pending',UTC_TIMESTAMP(6),UTC_TIMESTAMP(6))`,
		id[:], op[:], kind, dbx.NullableID(account), recipient, version, dbx.NullableID(action), dbx.NullableID(challenge), kind, sealed)
	return err
}

func (p *Service) QueueNotice(ctx context.Context, tx *sql.Tx, op, recipient uuid.UUID, template string) error {
	if recipient == uuid.Nil {
		return nil
	}
	id := uuid.New()
	_, err := tx.ExecContext(ctx, `INSERT INTO mail_delivery (id,operation_id,kind,account_id,recipient,expected_email_version,
		template_key,state,created_at,next_attempt_at,completed_at,last_error_code)
		SELECT ?,?,'notice',u.id,COALESCE(e.display_email,''),u.email_version,?,IF(e.normalized IS NULL,'cancelled','pending'),
			UTC_TIMESTAMP(6),UTC_TIMESTAMP(6),IF(e.normalized IS NULL,UTC_TIMESTAMP(6),NULL),IF(e.normalized IS NULL,'NO_VERIFIED_ADDRESS',NULL)
		FROM account u LEFT JOIN email_claim e ON e.bound_account_id=u.id AND e.verified_at IS NOT NULL WHERE u.id=?
		ON DUPLICATE KEY UPDATE mail_delivery.id=mail_delivery.id`, id[:], op[:], template, recipient[:])
	return err
}

type DeliveryMail struct {
	ID                       uuid.UUID
	Recipient, Subject, Body string
}

type MailJob struct {
	ID      uuid.UUID
	account uuid.UUID
}

const currentMail = `CASE m.kind WHEN 'verify_address' THEN c.live_slot=1 AND c.expires_at>UTC_TIMESTAMP(6)
	WHEN 'credential_action' THEN a.live_slot=1 AND a.expires_at>UTC_TIMESTAMP(6)
	WHEN 'notice' THEN EXISTS(SELECT 1 FROM email_claim e WHERE e.bound_account_id=u.id AND e.verified_at IS NOT NULL AND e.display_email=m.recipient)
	ELSE TRUE END AND (m.kind='address_changed' OR m.account_id IS NULL OR m.expected_email_version=u.email_version)`

const mailSources = `mail_delivery m LEFT JOIN credential_action a ON a.id=m.action_id LEFT JOIN email_challenge c ON c.id=m.challenge_id
	LEFT JOIN account u ON u.id=m.account_id`

func (p *Service) RetryMail(ctx context.Context, tx *sql.Tx, id uuid.UUID) (sql.Result, error) {
	return tx.ExecContext(ctx, `UPDATE `+mailSources+` SET m.next_attempt_at=GREATEST(m.created_at,UTC_TIMESTAMP(6))
		WHERE m.id=? AND m.state='pending' AND (`+currentMail+`)`, id[:])
}

// NextMail selects a candidate for SMTP preparation without locking its account.
// DeliverMail rechecks the candidate before any recipient information is sent.
func (p *Service) NextMail(ctx context.Context) (MailJob, error) {
	var job MailJob
	err := p.db.QueryRowContext(ctx, `SELECT id,account_id FROM mail_delivery
		WHERE state='pending' AND next_attempt_at<=UTC_TIMESTAMP(6)
		ORDER BY next_attempt_at,id LIMIT 1`).Scan(&job.ID, &job.account)
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return job, err
}

// DeliverMail orders the bounded SMTP handoff against account and email changes.
// The sender must use its own shorter deadline so the transaction can record its result.
func (p *Service) DeliverMail(ctx context.Context, job MailJob, send func(DeliveryMail) error) error {
	if job.ID == uuid.Nil {
		return nil
	}
	tx, err := dbx.Begin(ctx, p.db)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var marker int
	if job.account != uuid.Nil {
		// Email and credential writes take the account lock before touching related rows.
		err := tx.QueryRowContext(ctx, "SELECT 1 FROM account WHERE id=? FOR UPDATE SKIP LOCKED", job.account[:]).Scan(&marker)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM mail_delivery WHERE id=? AND state='pending'
		AND account_id <=> ? AND next_attempt_at<=UTC_TIMESTAMP(6) FOR UPDATE SKIP LOCKED`,
		job.ID[:], dbx.NullableID(job.account)).Scan(&marker)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	mail, valid, err := p.readMail(ctx, tx, job.ID)
	if err != nil {
		return err
	}
	var sendErr error
	if valid {
		sendErr = send(mail)
	}
	if err := finishMail(ctx, tx, job.ID, valid, sendErr); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Service) readMail(ctx context.Context, tx *sql.Tx, id uuid.UUID) (DeliveryMail, bool, error) {
	var m DeliveryMail
	m.ID = id
	var valid bool
	var kind, purpose, template string
	var created time.Time
	var sealed []byte
	err := tx.QueryRowContext(ctx, `SELECT m.kind,m.recipient,m.secret_envelope,COALESCE(c.purpose,a.purpose,''),m.template_key,m.created_at,
		COALESCE((`+currentMail+`),FALSE) FROM `+mailSources+` WHERE m.id=?`, id[:]).
		Scan(&kind, &m.Recipient, &sealed, &purpose, &template, &created, &valid)
	if err != nil || !valid {
		return m, valid, err
	}
	base := p.actionOrigin
	switch kind {
	case "notice":
		occurred := created.In(time.FixedZone("UTC+08:00", 8*60*60)).Format(time.RFC3339)
		if template == "account_frozen" {
			m.Subject = "OpenAuth 账号冻结通知"
			m.Body = "您的 OpenAuth 账号已冻结。如需核实或恢复访问，请联系管理员。"
		} else {
			m.Subject = "OpenAuth 审批通过通知"
			m.Body = "您的 OpenAuth 申请已通过。请登录平台查看结果。"
		}
		m.Body += "\r\n发生时间 " + occurred + "\r\n平台入口 " + base
	case "address_changed":
		m.Subject = "OpenAuth 邮箱更新通知"
		m.Body = "您的 OpenAuth 邮箱绑定已变更。如非本人操作，请联系管理员。"
	default:
		code, err := p.cipher.Open("mail/"+m.ID.String(), sealed)
		if err != nil {
			return m, false, err
		}
		path := "/credentials/action"
		m.Subject = "OpenAuth 凭据操作"
		if purpose == "change" && kind == "credential_action" {
			path = "/credentials/email-confirm"
			m.Subject = "OpenAuth 确认新邮箱"
		}
		if kind == "verify_address" {
			path = "/register"
			if purpose != "register" {
				path = "/credentials/email"
			}
			m.Subject = "OpenAuth 邮箱验证"
		}
		m.Body = "请打开以下链接继续操作。链接中的代码仅在有效期内使用。\r\n" + base + path + "#code=" + code
		if template == "registration_approved" {
			m.Subject = "OpenAuth 注册申请通过及账号激活"
			m.Body = "您的 OpenAuth 注册申请已通过。\r\n" + m.Body
		}
	}
	return m, true, nil
}

func finishMail(ctx context.Context, tx *sql.Tx, id uuid.UUID, valid bool, sendErr error) error {
	if !valid || sendErr == nil {
		state := "sent"
		var code any
		if !valid {
			state = "cancelled"
			code = "RECIPIENT_OR_ACTION_STALE"
		}
		_, err := tx.ExecContext(ctx, `UPDATE mail_delivery SET state=?,completed_at=UTC_TIMESTAMP(6),secret_envelope=NULL,last_error_code=?,
			attempts=attempts+? WHERE id=?`, state, code, valid, id[:])
		return err
	}
	_, err := tx.ExecContext(ctx, `UPDATE mail_delivery SET attempts=attempts+1,next_attempt_at=TIMESTAMPADD(MINUTE,1,UTC_TIMESTAMP(6)),
		last_error_code='SMTP_UNAVAILABLE' WHERE id=?`, id[:])
	return err
}
