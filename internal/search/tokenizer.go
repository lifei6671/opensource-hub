package search

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/yanyiwu/gojieba"
)

type Tokenizer struct {
	mu    sync.Mutex
	jieba *gojieba.Jieba
}

func New(dir string) (*Tokenizer, error) {
	paths := []string{gojieba.DICT_PATH, gojieba.HMM_PATH, gojieba.USER_DICT_PATH, gojieba.IDF_PATH, gojieba.STOP_WORDS_PATH}
	if dir != "" {
		for i, p := range paths {
			paths[i] = filepath.Join(dir, filepath.Base(p))
		}
	}
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return nil, fmt.Errorf("GoJieba dictionary: %w", err)
		}
		f.Close()
	}
	return &Tokenizer{jieba: gojieba.NewJieba(paths...)}, nil
}
func (t *Tokenizer) Tokens(text string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.Join(t.jieba.CutForSearch(text, true), " ")
}
func (t *Tokenizer) Close() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.jieba != nil {
		t.jieba.Free()
		t.jieba = nil
	}
}

// RebuildTx uses the caller's transaction so publication and index state cannot diverge.
func (t *Tokenizer) RebuildTx(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT a.id,coalesce(nullif(a.name_zh,''),a.name),a.name,a.tagline,a.description_md,
 coalesce((SELECT group_concat(alias,' ') FROM app_aliases WHERE app_id=a.id),''),
 coalesce((SELECT group_concat(t.name,' ') FROM tags t JOIN app_tags at ON at.tag_id=t.id WHERE at.app_id=a.id),''),
 coalesce((SELECT group_concat(v.name,' ') FROM alternatives v JOIN app_alternatives av ON av.alternative_id=v.id WHERE av.app_id=a.id),'')
 FROM apps a WHERE a.visibility='published' AND a.approval_state='approved' ORDER BY a.id`)
	if err != nil {
		return err
	}
	type document struct {
		id     int64
		fields [6]string
	}
	var docs []document
	for rows.Next() {
		var d document
		var name, original, tagline, body, aliases, tags, alternatives string
		if err = rows.Scan(&d.id, &name, &original, &tagline, &body, &aliases, &tags, &alternatives); err != nil {
			rows.Close()
			return err
		}
		d.fields = [6]string{name + " " + original, aliases, alternatives, tags, tagline, body}
		docs = append(docs, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM app_search"); err != nil {
		return err
	}
	for _, d := range docs {
		args := []any{d.id}
		for _, s := range d.fields {
			args = append(args, t.Tokens(s))
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO app_search(rowid,name,aliases,alternatives,tags,tagline,body) VALUES(?,?,?,?,?,?,?)", args...); err != nil {
			return err
		}
	}
	return nil
}

// IndexAppTx changes only the affected document inside the business transaction.
func (t *Tokenizer) IndexAppTx(ctx context.Context, tx *sql.Tx, id int64) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM app_search WHERE rowid=?", id); err != nil {
		return err
	}
	var fields [6]string
	err := tx.QueryRowContext(ctx, `SELECT a.name||' '||a.name_zh,
 coalesce((SELECT group_concat(alias,' ') FROM app_aliases WHERE app_id=a.id),''),
 coalesce((SELECT group_concat(v.name,' ') FROM alternatives v JOIN app_alternatives av ON av.alternative_id=v.id WHERE av.app_id=a.id),''),
 coalesce((SELECT group_concat(t.name,' ') FROM tags t JOIN app_tags at ON at.tag_id=t.id WHERE at.app_id=a.id),''),a.tagline,a.description_md
 FROM apps a WHERE a.id=? AND a.visibility='published' AND a.approval_state='approved'`, id).Scan(&fields[0], &fields[1], &fields[2], &fields[3], &fields[4], &fields[5])
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	args := []any{id}
	for _, s := range fields {
		args = append(args, t.Tokens(s))
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO app_search(rowid,name,aliases,alternatives,tags,tagline,body) VALUES(?,?,?,?,?,?,?)", args...)
	return err
}
