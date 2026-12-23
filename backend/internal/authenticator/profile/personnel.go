package profile

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
	"open-auth/internal/authenticator/filebinding"
)

func (a *Avatars) personnel(ctx context.Context, db *sql.DB) (*mongo.Collection, bson.Binary, error) {
	if a == nil {
		return nil, bson.Binary{}, errors.New("file storage unavailable")
	}
	owner, e := a.dataset(ctx, db)
	return a.collection.Database().Collection("personnel_blob"), owner, e
}
func (a *Avatars) StoreDocument(ctx context.Context, db *sql.DB, id uuid.UUID, b []byte) error {
	col, owner, e := a.personnel(ctx, db)
	if e != nil {
		return e
	}
	_, e = col.InsertOne(ctx, bson.M{"_id": binaryID(id), "dataset_id": owner, "body": b, "created_at": time.Now().UTC()})
	return e
}
func (a *Avatars) Document(ctx context.Context, db *sql.DB, id uuid.UUID) ([]byte, error) {
	col, owner, e := a.personnel(ctx, db)
	if e != nil {
		return nil, e
	}
	var doc struct {
		Body []byte `bson:"body"`
	}
	e = col.FindOne(ctx, bson.M{"_id": binaryID(id), "dataset_id": owner}).Decode(&doc)
	return doc.Body, e
}

func (a *Avatars) ReapDocuments(ctx context.Context, db *sql.DB) error {
	col, owner, e := a.personnel(ctx, db)
	if e != nil {
		return e
	}
	if e = filebinding.Verify(ctx, db); e != nil {
		return e
	}
	age := time.Now().UTC().Add(-24 * time.Hour)
	rows, e := col.Find(ctx, bson.M{"dataset_id": owner, "created_at": bson.M{"$lt": age}}, options.Find().SetProjection(bson.M{"_id": 1}))
	if e != nil {
		return e
	}
	defer rows.Close(ctx)
	for rows.Next(ctx) {
		var doc struct {
			ID bson.Binary `bson:"_id"`
		}
		if e = rows.Decode(&doc); e != nil {
			return e
		}
		if doc.ID.Subtype != 4 || len(doc.ID.Data) != 16 {
			return errors.New("invalid personnel document identifier")
		}
		// An open draft and a pending review can still bind their staged files.
		// A zero-person legacy staging record cannot be bound to a valid request.
		var discarded bool
		e = db.QueryRowContext(ctx, `SELECT (f.bound <=> FALSE) AND f.revision IS NULL AND f.created_at<?
 AND (f.person_id=? OR EXISTS(SELECT 1 FROM personnel_request r WHERE r.id=f.request_id AND r.person_id=f.person_id
 AND (f.category<>'decision' OR r.state<>'pending'))) FROM personnel_file f WHERE f.id=?`, age, uuid.Nil[:], doc.ID.Data).Scan(&discarded)
		if e != nil && !errors.Is(e, sql.ErrNoRows) {
			return e
		}
		if e == nil {
			if !discarded {
				continue
			}
			// Submission binding and the guarded delete contend on the same row.
			result, err := db.ExecContext(ctx, `DELETE FROM personnel_file WHERE id=? AND NOT bound AND revision IS NULL`, doc.ID.Data)
			if err != nil {
				return err
			}
			n, err := result.RowsAffected()
			if err != nil {
				return err
			}
			if n != 1 {
				continue
			}
		}
		if _, e = col.DeleteOne(ctx, bson.M{"_id": doc.ID, "dataset_id": owner}); e != nil {
			return e
		}
	}
	return rows.Err()
}

// VerifyDocuments checks every retained reference, including approval evidence
// and superseded contracts. Run while writes are stopped after a paired restore.
func (a *Avatars) VerifyDocuments(ctx context.Context, db *sql.DB) (int, error) {
	if _, _, err := a.personnel(ctx, db); err != nil {
		return 0, err
	}
	if err := filebinding.Verify(ctx, db); err != nil {
		return 0, err
	}
	n := 0
	var after []byte
	for {
		type reference struct {
			id     uuid.UUID
			person uuid.UUID
			size   int
			hash   string
		}
		rows, e := db.QueryContext(ctx, "SELECT id,person_id,size_bytes,digest FROM personnel_file WHERE id>COALESCE(?,X'') ORDER BY id LIMIT 128", after)
		if e != nil {
			return n, e
		}
		var batch []reference
		for rows.Next() {
			var r reference
			if e = rows.Scan(&r.id, &r.person, &r.size, &r.hash); e != nil {
				rows.Close()
				return n, e
			}
			batch = append(batch, r)
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return n, e
		}
		if len(batch) == 0 {
			return n, nil
		}
		for _, r := range batch {
			if r.person == uuid.Nil {
				return n, fmt.Errorf("personnel file %s has no valid person", r.id)
			}
			data, e := a.Document(ctx, db, r.id)
			if e != nil || len(data) != r.size || fmt.Sprintf("%x", sha256.Sum256(data)) != r.hash {
				return n, fmt.Errorf("personnel file %s missing or corrupt", r.id)
			}
			after = r.id[:]
			n++
		}
	}
}
