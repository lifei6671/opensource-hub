// acceptance-fixture creates synthetic data in a NEW directory. Only an explicit
// dedicated-test R2 configuration enables remote replica ownership setup.
// It is never included in the production runtime image or called by the server.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/auth"
	"github.com/lifei6671/opensource-hub/internal/config"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/objectstore"
	"github.com/lifei6671/opensource-hub/internal/ops"
	"github.com/lifei6671/opensource-hub/internal/search"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	out := flag.String("out", "", "new isolated output directory (must not exist)")
	r2Config := flag.String("r2-test-config", "", "optional dedicated-test R2 config for full-stack acceptance")
	flag.Parse()
	if *out == "" || flag.NArg() != 0 {
		return errors.New("usage: acceptance-fixture --out NEW_DIRECTORY")
	}
	dir, err := filepath.Abs(*out)
	if err != nil {
		return err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return fmt.Errorf("refuse existing output; use a fresh directory: %w", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	db, err := database.Open(filepath.Join(dir, "app.db"), true)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.Migrate(ctx); err != nil {
		return err
	}
	tokenizer, err := search.New(os.Getenv("JIEBA_DICT_DIR"))
	if err != nil {
		return err
	}
	defer tokenizer.Close()
	passwordHash, err := auth.HashPassword("acceptance-only-password")
	if err != nil {
		return err
	}
	state := ops.State{SchemaVersion: 1, InstanceUID: uuid.NewString(), ReplicaPrefix: "litestream/acceptance/" + uuid.NewString(), DownloadsEnabled: true, ReplayComplete: true}
	var replica objectstore.Store
	if *r2Config != "" {
		replica, err = fixtureReplica(*r2Config, &state)
		if err != nil {
			return err
		}
	}
	tx, err := db.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO settings(key,value) VALUES('instance_uid',?),('replica_prefix',?),('acceptance_fixture','synthetic-5000-100000');INSERT INTO admins VALUES(1,'admin',?,0);INSERT INTO categories(id,slug,name) VALUES(1,'development','开发工具');INSERT INTO tags(id,slug,name) VALUES(1,'terminal','终端');INSERT INTO download_providers(id,resource_uid,name,type,host,enabled,approval_state,authorization_note) VALUES(1,?,'GitHub 官方','official','github.com',1,'approved','Synthetic acceptance source; no binary fetching')`, state.InstanceUID, state.ReplicaPrefix, passwordHash, download.OfficialUID); err != nil {
		return err
	}
	app, err := tx.PrepareContext(ctx, `INSERT INTO apps(id,resource_uid,slug,name,name_zh,tagline,description_md,visibility,approval_state,featured,license,created_at,updated_at,published_at) VALUES(?,?,?,?,?,?,?,?,'approved',?,'MIT',?,?,?)`)
	if err != nil {
		return err
	}
	defer app.Close()
	upstream, err := tx.PrepareContext(ctx, `INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url,sync_enabled) VALUES(?,?,'github',?,'acceptance',?,?,0)`)
	if err != nil {
		return err
	}
	defer upstream.Close()
	release, err := tx.PrepareContext(ctx, `INSERT INTO releases(id,app_id,upstream_id,external_release_id,tag_name,title,changelog_md,visibility,published_at,synced_at) VALUES(?,?,?,?,'v1.0','Acceptance release','Synthetic release notes','published',?,?)`)
	if err != nil {
		return err
	}
	defer release.Close()
	asset, err := tx.PrepareContext(ctx, `INSERT INTO release_assets(id,release_id,external_asset_id,filename,platform,architecture,format,package_type,size_bytes,sha256,official_url,upstream_updated_at,visibility,recommended) VALUES(?,?,?,?,?,'x64','zip','archive',1048576,?, ?,?,'published',?)`)
	if err != nil {
		return err
	}
	defer asset.Close()
	source, err := tx.PrepareContext(ctx, `INSERT INTO asset_sources(id,asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision) VALUES(?,?,1,?,1,'approved',?,1)`)
	if err != nil {
		return err
	}
	defer source.Close()
	const count = 5000
	const perApp = 20
	const stamp int64 = 1795824000
	digest := strings.Repeat("a", 64)
	body := strings.Repeat("用于开发与资料整理的终端工具，支持中文检索、跨平台运行与键盘操作。\n\n", 8)
	for id := 1; id <= count; id++ {
		slug := fmt.Sprintf("tool-%05d", id)
		name := fmt.Sprintf("Tool%05d", id)
		visibility := "published"
		if id%10 == 0 {
			visibility = "draft"
		}
		if id%20 == 0 {
			visibility = "hidden"
		}
		if id%40 == 0 {
			visibility = "blocked"
		}
		if _, err = app.ExecContext(ctx, id, uuid.NewString(), slug, name, fmt.Sprintf("压测样例%05d", id), "合成的开发终端与文件工具", body, visibility, id <= 20, stamp, stamp+int64(id), stamp); err != nil {
			return err
		}
		repoID := strconv.Itoa(100000 + id)
		releaseID := strconv.Itoa(200000 + id)
		if _, err = upstream.ExecContext(ctx, id, id, repoID, slug, "https://github.com/acceptance/"+slug); err != nil {
			return err
		}
		if _, err = release.ExecContext(ctx, id, id, id, releaseID, stamp, stamp); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO app_categories VALUES(?,1);INSERT INTO app_tags VALUES(?,1);INSERT INTO app_platforms VALUES(?,'windows'),(?,'linux');INSERT INTO app_aliases VALUES(?,?)`, id, id, id, id, id, "BenchAlias"+strconv.Itoa(id)); err != nil {
			return err
		}
		for n := 1; n <= perApp; n++ {
			assetID := (id-1)*perApp + n
			externalID := strconv.Itoa(900000 + assetID)
			name := fmt.Sprintf("%s-%02d.zip", slug, n)
			raw := "https://github.com/acceptance/" + slug + "/releases/download/v1.0/" + name
			platform := "windows"
			if n%2 == 0 {
				platform = "linux"
			}
			if _, err = asset.ExecContext(ctx, assetID, id, externalID, name, platform, digest, raw, stamp, n == 1); err != nil {
				return err
			}
			fp := download.Fingerprint(repoID, releaseID, externalID, name, 1048576, digest, stamp, raw)
			if _, err = source.ExecContext(ctx, assetID, assetID, raw, fp); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE apps SET preferred_release_id=id"); err != nil {
		return err
	}
	if err = tokenizer.RebuildTx(ctx, tx); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if err = db.Integrity(ctx); err != nil {
		return err
	}
	var apps, assets, public, indexed int
	for q, target := range map[string]*int{"SELECT count(*) FROM apps": &apps, "SELECT count(*) FROM release_assets": &assets, "SELECT count(*) FROM apps WHERE visibility='published' AND approval_state='approved'": &public, "SELECT count(*) FROM app_search": &indexed} {
		if err = db.Read.QueryRowContext(ctx, q).Scan(target); err != nil {
			return err
		}
	}
	if apps != count || assets != count*perApp || public != 4500 || indexed != public {
		return errors.New("fixture count or public index invariant failed")
	}
	if err = ops.SaveState(filepath.Join(dir, "app.db.state.json"), state); err != nil {
		return err
	}
	if err = db.Close(); err != nil {
		return err
	}
	if replica != nil {
		b, e := json.Marshal(ops.Owner{InstanceUID: state.InstanceUID, ReplicaPrefix: state.ReplicaPrefix})
		if e != nil {
			return e
		}
		if e = objectstore.PutBytes(ctx, replica, "_hub-owner.json", b, "application/json"); e != nil {
			return errors.New("dedicated-test R2 owner upload failed")
		}
		if e = ops.CheckRemoteOwner(ctx, replica, state); e != nil {
			return errors.New("dedicated-test R2 owner readback failed")
		}
	}
	info, err := os.Stat(filepath.Join(dir, "app.db"))
	if err != nil {
		return err
	}
	report := map[string]any{"fixture": "synthetic-5000-100000", "created_at": time.Now().UTC(), "apps": apps, "assets": assets, "public_apps": public, "indexed": indexed, "database_bytes": info.Size(), "replica_prefix": state.ReplicaPrefix, "downloads_enabled": true, "sync_enabled": false, "binary_fetching": false, "dedicated_r2": replica != nil}
	b, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(dir, "fixture.json"), b, 0600); err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

func fixtureReplica(path string, state *ops.State) (objectstore.Store, error) {
	var input struct {
		Schema      int    `json:"schema_version"`
		Environment string `json:"environment"`
		Endpoint    string `json:"endpoint"`
		Bucket      string `json:"bucket"`
		Prefix      string `json:"prefix"`
		Primary     struct {
			AccessKey string `json:"access_key_id"`
			SecretKey string `json:"secret_access_key"`
		} `json:"primary"`
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return nil, errors.New("dedicated-test R2 config unreadable")
	}
	if json.Unmarshal(b, &input) != nil || input.Schema != 1 || input.Environment != "dedicated-test" || input.Prefix == "" {
		return nil, errors.New("dedicated-test R2 config required")
	}
	state.ReplicaPrefix = strings.TrimSuffix(input.Prefix, "/") + "/performance/" + uuid.NewString() + "/app.db"
	return objectstore.New(config.Storage{Endpoint: input.Endpoint, Bucket: input.Bucket, Prefix: state.ReplicaPrefix, AccessKey: input.Primary.AccessKey, SecretKey: input.Primary.SecretKey})
}
