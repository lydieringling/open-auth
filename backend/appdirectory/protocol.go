// Package appdirectory consumes the application directory into a business database.
package appdirectory

import (
	"encoding/json/v2"
	"errors"
	"time"

	"github.com/google/uuid"
)

const (
	CompleteMapping = "complete"
	PartialMapping  = "partial"
)

type DirectoryPolicy struct {
	MappingMode   string `json:"mapping_mode"`
	Permission    string `json:"permission"`
	LocalAccounts string `json:"local_accounts"`
}

type DirectoryStatus struct {
	DirectoryPolicy
	Registration uuid.UUID  `json:"registration_id"`
	State        string     `json:"registration_state"`
	ScopeVersion uint64     `json:"scope_version,string"`
	Epoch        uuid.UUID  `json:"epoch"`
	Recovery     uint64     `json:"recovery_generation,string"`
	Ready        bool       `json:"ready"`
	Acked        uint64     `json:"acked_seq,string"`
	Delivered    uint64     `json:"delivered_seq,string"`
	LastAck      *time.Time `json:"last_ack_at,omitempty"`
}

type MappingReview struct {
	Version  uint64 `json:"scope_version,string"`
	Prepared *bool  `json:"prepared"`
}

type Organization struct {
	ID     uuid.UUID  `json:"id"`
	Parent *uuid.UUID `json:"parent_id"`
	Kind   string     `json:"kind"`
	Name   string     `json:"name"`
	State  string     `json:"state"`
}

type Identity struct {
	Issuer  string `json:"iss"`
	Subject string `json:"sub"`
}

type PersonStatus struct {
	Identity
	PersonID  uuid.UUID    `json:"person_id,omitzero"`
	State     string       `json:"state"`
	Frozen    bool         `json:"frozen"`
	HireDate  OptionalDate `json:"hire_date,omitzero"`
	Relations []Relation   `json:"relations,omitempty"`
}

// OptionalDate distinguishes a withheld field from an authorized, empty date.
type OptionalDate struct {
	Present bool
	Value   *string
}

func (d OptionalDate) IsZero() bool { return !d.Present }

func (d OptionalDate) MarshalJSON() ([]byte, error) { return json.Marshal(d.Value) }

func (d *OptionalDate) UnmarshalJSON(data []byte) error {
	var value *string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	if value != nil {
		date, err := time.Parse(time.DateOnly, *value)
		if err != nil || date.Year() < 1000 || date.Format(time.DateOnly) != *value {
			return errors.New("invalid hire date")
		}
	}
	*d = OptionalDate{Present: true, Value: value}
	return nil
}

type Person struct {
	PersonStatus
	DisplayName string `json:"display_name"`
}

type Relation struct {
	ID           uuid.UUID `json:"id"`
	Organization uuid.UUID `json:"organization_id"`
	Kind         string    `json:"kind"`
	ValidFrom    time.Time `json:"valid_from,omitzero"`
	Position     *Position `json:"position,omitempty"`
}

type Position struct {
	Code      string    `json:"code"`
	Name      string    `json:"name"`
	ValidFrom time.Time `json:"valid_from"`
	Version   uint64    `json:"version,string"`
}

type PersonUpdate struct {
	Identity
	Person    *Person    `json:"person"`
	Relations []Relation `json:"relations"`
}

type Changes struct {
	Organizations []Organization `json:"organizations"`
	People        []PersonUpdate `json:"people"`
}

type Event struct {
	ID  uuid.UUID `json:"event_id"`
	Seq uint64    `json:"seq,string"`
	At  time.Time `json:"committed_at"`
	Changes
}

type SnapshotRelation struct {
	Identity
	Relation
}

type SnapshotItem struct {
	Organization *Organization     `json:"organization,omitempty"`
	Person       *Person           `json:"person,omitempty"`
	Relation     *SnapshotRelation `json:"relation,omitempty"`
}

type DirectoryEpoch struct {
	Epoch uuid.UUID `json:"epoch"`
}

type DirectoryManifest struct {
	DirectoryEpoch
	Watermark uint64    `json:"watermark,string"`
	Pages     uint32    `json:"page_count"`
	Expires   time.Time `json:"expires_at"`
}

type DirectoryPageRequest struct {
	DirectoryEpoch
	Page *uint32 `json:"page"`
}

type DirectoryPage struct {
	DirectoryEpoch
	Page  uint32         `json:"page"`
	Items []SnapshotItem `json:"items"`
}

type DirectoryBatch struct {
	DirectoryEpoch
	Events   []Event `json:"events"`
	Receipt  string  `json:"receipt,omitempty"`
	CaughtUp bool    `json:"caught_up"`
}

type DirectoryAck struct {
	DirectoryEpoch
	Receipt string `json:"receipt"`
}
