package database

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"
)

func Audit(ctx context.Context, tx *sql.Tx, actor int64, action, kind string, id int64, before, after any) error {
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO audit_logs(actor_id,action,entity_type,entity_id,summary,before_json,after_json,created_at) VALUES(?,?,?,?,?,?,?,?)", actor, action, kind, id, action, string(b), string(a), time.Now().Unix())
	return err
}
