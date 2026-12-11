package main

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"mime"
	"net"
	"net/smtp"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"open-auth/internal/authenticator"
	"open-auth/internal/authenticator/credential"
	"open-auth/internal/authenticator/session"
	"open-auth/internal/config/secret"
)

func configurePlatform(ctx context.Context, p *session.Service) error {
	version, err := strconv.ParseUint(os.Getenv("OPEN_AUTH_ADMIN_CONFIG_VERSION"), 10, 64)
	if err != nil {
		return errors.New("OPEN_AUTH_ADMIN_CONFIG_VERSION must be a positive integer")
	}
	data, err := secret.ReadSecret("env:OPEN_AUTH_ADMIN_PASSWORD", "administrator-password")
	if err != nil {
		return errors.New("OPEN_AUTH_ADMIN_PASSWORD is required")
	}
	defer clear(data)
	if err := p.Initialize(ctx, version, os.Getenv("OPEN_AUTH_ADMIN_LOGIN"), os.Getenv("OPEN_AUTH_ADMIN_ALIAS"), string(data)); err != nil {
		return fmt.Errorf("administrator initialization or recovery refused: %w", safeInitializationError(err))
	}
	return p.CheckReady(ctx)
}

func safeInitializationError(err error) error {
	if errors.Is(err, authenticator.ErrConflict) {
		return err
	}
	return errors.New("check the deployment inputs, configured platform client and database")
}

type smtpEnvelope struct {
	conn   net.Conn
	client *smtp.Client
	from   string
}

func (p mailProbe) prepare(ctx context.Context, from string) (smtpEnvelope, error) {
	host, _, _ := net.SplitHostPort(p.endpoint)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", p.endpoint)
	if err != nil {
		return smtpEnvelope{}, err
	}
	prepared := false
	defer func() {
		if !prepared {
			conn.Close()
		}
	}()
	cancel := context.AfterFunc(ctx, func() { conn.Close() })
	defer cancel()
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return smtpEnvelope{}, err
	}
	if p.requireTLS {
		if err := c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
			return smtpEnvelope{}, err
		}
	}
	if p.username != "" {
		if err := c.Auth(smtp.PlainAuth("", p.username, p.password, host)); err != nil {
			return smtpEnvelope{}, err
		}
	}
	if err := c.Mail(from); err != nil {
		return smtpEnvelope{}, err
	}
	prepared = true
	return smtpEnvelope{conn: conn, client: c, from: from}, nil
}

func (p smtpEnvelope) send(ctx context.Context, m credential.DeliveryMail) error {
	cancel := context.AfterFunc(ctx, func() { p.conn.Close() })
	defer cancel()
	if deadline, ok := ctx.Deadline(); ok {
		if err := p.conn.SetDeadline(deadline); err != nil {
			return err
		}
	}
	if err := p.client.Rcpt(m.Recipient); err != nil {
		return err
	}
	d, err := p.client.Data()
	if err != nil {
		return err
	}
	message := strings.Join([]string{"From: " + p.from, "To: " + m.Recipient, "Subject: " + mime.QEncoding.Encode("UTF-8", m.Subject),
		"MIME-Version: 1.0", "Content-Type: text/plain; charset=UTF-8", "", m.Body}, "\r\n")
	if _, err := d.Write([]byte(message)); err != nil {
		return err
	}
	return d.Close()
}

func (d *dependencies) deliver(ctx context.Context, p *credential.Service, from string) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		work, cancel := context.WithTimeout(ctx, requestBudget)
		job, err := p.NextMail(work)
		cancel()
		if err == nil && job.ID != uuid.Nil {
			d.deliverMail(ctx, p, job, from)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (d *dependencies) deliverMail(ctx context.Context, p *credential.Service, job credential.MailJob, from string) {
	prepare, cancel := context.WithTimeout(ctx, requestBudget)
	envelope, prepareErr := d.smtp.prepare(prepare, from)
	cancel()
	if prepareErr == nil {
		defer envelope.conn.Close()
	}

	work, cancel := context.WithTimeout(ctx, 2*requestBudget)
	defer cancel()
	_ = p.DeliverMail(work, job, func(mail credential.DeliveryMail) error {
		if prepareErr != nil {
			return prepareErr
		}
		// Leave time for the database to record the outcome after SMTP accepts or times out.
		handoff, cancel := context.WithTimeout(work, 2*time.Second)
		defer cancel()
		return envelope.send(handoff, mail)
	})
}
