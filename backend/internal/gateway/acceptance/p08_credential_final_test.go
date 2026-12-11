package acceptance_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"
	"open-auth/internal/authenticator/credential"
	"open-auth/internal/authenticator/operation"
	"open-auth/internal/authenticator/profile"
)

func TestP08HireDateKeepsActiveCredentials(t *testing.T) {
	f := newM3Fixture(t)
	s := f.s
	member := consolePerson(t, f, f.owner.Base, "P08 active credential member")
	endpoint := memberEndpoint + member.id.String()
	const address = "p08-managed-change@example.test"
	const firstDate = "2018-06-07"
	const secondDate = "2019-06-07"
	issue := func(purpose, channel, email string) operation.Result {
		t.Helper()
		var out operation.Result
		requestJSON(t, f.admin, s.origin, "POST", endpoint+"/credential-actions", "", map[string]any{
			"purpose": purpose, "channel": channel, "email": email, "identity_verified": true,
			"current_password": f.adminPassword, "reason": "Issue a controlled action before editing the date",
		}, &out, 200)
		return out
	}
	edit := func(date string) {
		t.Helper()
		before := p08Member(t, f, f.admin, uuid.Nil, member.id)
		updated := p08HireDate(t, f, f.admin, uuid.Nil, member.id, date, before.Version, "", 200)
		if updated.Version != fmt.Sprint(before.Version+1) {
			t.Fatal("date edit did not advance optimistic concurrency")
		}
	}

	reset := issue("reset", "in_person", "")
	edit(firstDate)
	public := newBrowser(t)
	password := testSecret(24)
	resetInput := map[string]string{"action_code": reset.Action, "new_password": password}
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/actions/redeem", "", resetInput, nil, 200)
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/actions/redeem", "", resetInput, nil, 400)
	loginBrowser(t, member.browser, s.origin, member.Login, password, nil)

	change := issue("change", "email", address)
	if change.State != "mail_pending" || change.Action != "" {
		t.Fatal("managed change did not queue an email without returning its action")
	}
	edit(secondDate)
	job, err := s.platform.Credentials.NextMail(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var delivered credential.DeliveryMail
	if err := s.platform.Credentials.DeliverMail(t.Context(), job, func(mail credential.DeliveryMail) error {
		delivered = mail
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	_, code, found := strings.Cut(strings.TrimSpace(delivered.Body), "#code=")
	if delivered.Recipient != address || !found || len(code) != 43 {
		t.Fatal("managed email change did not reach its intended recipient with a confirmation action")
	}
	changeInput := map[string]string{"action_code": code}
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/email-actions/redeem", "", changeInput, nil, 200)
	requestJSON(t, public, s.origin, "POST", "/v1/credentials/email-actions/redeem", "", changeInput, nil, 400)
	loginBrowser(t, member.browser, s.origin, address, password, nil)
	var updated profile.View
	requestJSON(t, member.browser, s.origin, "GET", "/v1/profile", "", nil, &updated, 200)
	if updated.HireDate == nil || *updated.HireDate != secondDate {
		t.Fatal("credential consumption did not preserve the edited date")
	}
}

func TestP08ControlledActionSupersession(t *testing.T) {
	for _, scenario := range []struct {
		purpose, channel, oldAddress, newAddress string
	}{
		{purpose: "reset", channel: "in_person"},
		{purpose: "change", channel: "email", oldAddress: "p08-first@example.test", newAddress: "p08-second@example.test"},
	} {
		t.Run(scenario.purpose, func(t *testing.T) {
			f := newM3Fixture(t)
			s := f.s
			member := consolePerson(t, f, f.owner.Base, "P08 replacement "+scenario.purpose)
			endpoint := memberEndpoint + member.id.String()
			issue := func(email, key string) operation.Result {
				t.Helper()
				var out operation.Result
				requestJSON(t, f.admin, s.origin, "POST", endpoint+"/credential-actions", key, map[string]any{
					"purpose": scenario.purpose, "channel": scenario.channel, "email": email, "identity_verified": true,
					"current_password": f.adminPassword, "reason": "Issue a controlled action",
				}, &out, 200)
				return out
			}
			first := issue(scenario.oldAddress, "")
			key := "p08-replacement-" + scenario.purpose
			replacement := issue(scenario.newAddress, key)
			if retry := issue(scenario.newAddress, key); retry.Operation != replacement.Operation {
				t.Fatal("issuance retry created a second replacement")
			}
			if first.ID == replacement.ID {
				t.Fatal("a fresh issuance kept its superseded action")
			}
			former := p08Activity(t, f, first.ID, member.id)

			before := p08Member(t, f, f.admin, uuid.Nil, member.id)
			requestJSON(t, f.admin, s.origin, "POST", endpoint+"/status", "", map[string]any{
				"frozen": true, "state": "active", "expected_version": fmt.Sprint(before.Version), "reason": "Freeze the fixture after supersession",
			}, nil, 200)
			p08DrainMessages(t, func() (bool, error) { return s.platform.Credentials.ReportMemberOutcome(t.Context()) })
			silent := p08Activity(t, f, replacement.ID, member.id)
			p08DrainMessages(t, func() (bool, error) { return s.platform.MaterializeMemberActivity(t.Context()) })

			if count(t, s.db, `SELECT COUNT(*) FROM member_activity WHERE id IN (?,?)
				AND JSON_CONTAINS(changes,JSON_OBJECT('action',?,'result','cancelled'))`, former[:], silent[:],
				"issue_"+scenario.purpose) != 2 {
				t.Fatal("both cancellation reasons must have recipient-safe audit records")
			}
			if count(t, s.db, "SELECT COUNT(*) FROM platform_message WHERE member_activity_id=? AND recipient_id=?", former[:], member.id[:]) != 1 {
				t.Fatal("the superseded controlled action did not produce a single recipient notice")
			}
			if count(t, s.db, "SELECT COUNT(*) FROM platform_message WHERE member_activity_id=?", silent[:]) != 0 {
				t.Fatal("cancellation caused by freezing sent a recipient notice")
			}
		})
	}
}
