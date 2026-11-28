package download

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/security"
)

type Provider struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	UID      string `json:"resource_uid"`
	Type     string `json:"type"`
	Host     string `json:"host"`
	Template string `json:"url_template"`
	Priority int    `json:"priority"`
	Enabled  bool   `json:"enabled"`
	Approval string `json:"approval_state"`
	Note     string `json:"authorization_note"`
	Revision int64  `json:"revision"`
	Health   string `json:"health_status"`
}
type ProviderInput struct {
	Revision int64   `json:"revision"`
	Name     *string `json:"name"`
	Type     *string `json:"type"`
	Host     *string `json:"host"`
	Template *string `json:"url_template"`
	Priority *int    `json:"priority"`
	Enabled  *bool   `json:"enabled"`
	Approval *string `json:"approval_state"`
	Note     *string `json:"authorization_note"`
	Reviewed bool    `json:"reviewed"`
	Reason   string  `json:"reason"`
}

func href(asset, source int64) string {
	return "/download/" + strconv.FormatInt(asset, 10) + "/" + strconv.FormatInt(source, 10)
}
func providersTx(ctx context.Context, tx *sql.Tx) ([]Provider, error) {
	rows, e := tx.QueryContext(ctx, `SELECT id,name,resource_uid,type,host,coalesce(url_template,''),priority,enabled,approval_state,authorization_note,revision,health_status FROM download_providers ORDER BY id`)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	list := []Provider{}
	for rows.Next() {
		var p Provider
		if e = rows.Scan(&p.ID, &p.Name, &p.UID, &p.Type, &p.Host, &p.Template, &p.Priority, &p.Enabled, &p.Approval, &p.Note, &p.Revision, &p.Health); e != nil {
			return nil, e
		}
		list = append(list, p)
	}
	return list, rows.Err()
}
func (s *Service) Providers(ctx context.Context) ([]Provider, error) {
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	p, e := providersTx(ctx, tx)
	if e != nil {
		return nil, e
	}
	return p, tx.Commit()
}
func providerTx(ctx context.Context, tx *sql.Tx, id int64) (Provider, error) {
	list, e := providersTx(ctx, tx)
	if e != nil {
		return Provider{}, e
	}
	for _, p := range list {
		if p.ID == id {
			return p, nil
		}
	}
	return Provider{}, apperror.NotFound()
}
func (s *Service) SaveProvider(ctx context.Context, id, actor int64, in ProviderInput) (Provider, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return Provider{}, e
	}
	defer tx.Rollback()
	p := Provider{UID: uuid.NewString(), Approval: "pending", Health: "unknown", Revision: 1}
	var old Provider
	if id > 0 {
		p, e = providerTx(ctx, tx, id)
		if e != nil {
			return p, e
		}
		old = p
		if in.Revision < 1 {
			return p, apperror.Invalid("请提供当前revision")
		}
		if in.Revision != p.Revision {
			return p, apperror.Conflict()
		}
	}
	if in.Name != nil {
		p.Name = *in.Name
	}
	if in.Type != nil {
		p.Type = *in.Type
	}
	if in.Host != nil {
		p.Host = *in.Host
	}
	if in.Template != nil {
		p.Template = *in.Template
	}
	if in.Priority != nil {
		p.Priority = *in.Priority
	}
	if in.Enabled != nil {
		p.Enabled = *in.Enabled
	}
	if in.Approval != nil {
		p.Approval = *in.Approval
	}
	if in.Note != nil {
		p.Note = *in.Note
	}
	changed := id > 0 && (p.Type != old.Type || p.Host != old.Host || p.Template != old.Template)
	if p.UID == OfficialUID && (p.Type != "official" || p.Host != "github.com" || p.Template != "") {
		return p, apperror.Invalid("保留官方来源的类型和地址不可修改")
	}
	if changed {
		p.Enabled = false
		p.Approval = "pending"
		p.Health = "unknown"
	}
	if strings.TrimSpace(p.Name) == "" || len(p.Name) > 100 || len(p.Note) > 2000 || len(in.Reason) > 2000 || !validHost(p.Host) || p.Priority < -1000 || p.Priority > 1000 {
		return p, apperror.Invalid("来源名称、主机、优先级或说明无效")
	}
	if p.Approval != "pending" && p.Approval != "approved" && p.Approval != "rejected" {
		return p, apperror.Invalid("审核状态无效")
	}
	if p.Type == "official" {
		if p.UID != OfficialUID || p.Host != "github.com" || p.Template != "" {
			return p, apperror.Invalid("官方来源配置固定")
		}
	} else if p.Type == "mirror" {
		if p.Template != "" {
			return p, apperror.Invalid("镜像按文件配置地址")
		}
	} else if p.Type == "github_proxy" {
		probe := Identity{Owner: "owner", Repository: "repo", Name: "file.zip", URL: "https://github.com/owner/repo/releases/download/v1/file.zip"}
		if _, ok := target(p, probe, ""); !ok {
			return p, apperror.Invalid("代理须使用固定HTTPS主机和单一文件占位符")
		}
	} else {
		return p, apperror.Invalid("来源类型无效")
	}
	if p.Enabled && p.Approval != "approved" {
		return p, apperror.Invalid("来源必须先审核")
	}
	if ((p.Approval == "approved" && (id == 0 || old.Approval != "approved")) || p.Enabled && (id == 0 || !old.Enabled)) && (!in.Reviewed || strings.TrimSpace(p.Note) == "" || strings.TrimSpace(in.Reason) == "") {
		return p, apperror.Invalid("启用或审核通过须明确复核并记录授权说明及原因")
	}
	if id > 0 {
		action := ""
		if old.Enabled && !p.Enabled {
			action = "disable"
		}
		if old.Approval == "approved" && p.Approval != "approved" {
			action = "revoke"
		}
		if action != "" {
			if strings.TrimSpace(in.Reason) == "" {
				return p, apperror.Invalid("停用或配置变更须说明原因")
			}
			if e = security.RestrictTx(ctx, tx, security.NewEvent(security.Resource{Kind: "provider", UID: p.UID}, action, in.Reason)); e != nil {
				return p, e
			}
		}
		p.Revision = old.Revision + 1
		_, e = tx.ExecContext(ctx, `UPDATE download_providers SET name=?,type=?,host=?,url_template=?,priority=?,enabled=?,approval_state=?,authorization_note=?,revision=?,health_status=? WHERE id=?`, p.Name, p.Type, p.Host, p.Template, p.Priority, p.Enabled, p.Approval, p.Note, p.Revision, p.Health, id)
		if e == nil && !changed {
			_, e = tx.ExecContext(ctx, "UPDATE asset_sources SET provider_revision=? WHERE provider_id=? AND provider_revision=?", p.Revision, id, old.Revision)
		}
	} else {
		var result sql.Result
		result, e = tx.ExecContext(ctx, `INSERT INTO download_providers(name,resource_uid,type,host,url_template,priority,enabled,approval_state,authorization_note) VALUES(?,?,?,?,?,?,?,?,?)`, p.Name, p.UID, p.Type, p.Host, p.Template, p.Priority, p.Enabled, p.Approval, p.Note)
		if e == nil {
			p.ID, e = result.LastInsertId()
		}
	}
	if e != nil {
		return p, e
	}
	if e = security.MatchPendingTx(ctx, tx); e != nil {
		return p, e
	}
	p, e = providerTx(ctx, tx, p.ID)
	if e != nil {
		return p, e
	}
	if e = database.Audit(ctx, tx, actor, "provider.save", "provider", p.ID, old, p); e != nil {
		return p, e
	}
	return p, tx.Commit()
}

type ManagedSource struct {
	ID               int64      `json:"id"`
	AssetID          int64      `json:"asset_id"`
	ProviderID       int64      `json:"provider_id"`
	URL              string     `json:"url"`
	Enabled          bool       `json:"enabled"`
	Approval         string     `json:"approval_state"`
	Fingerprint      string     `json:"asset_fingerprint"`
	ProviderRevision int64      `json:"provider_revision"`
	Revision         int64      `json:"revision"`
	Health           string     `json:"health_status"`
	CheckedAt        *time.Time `json:"checked_at"`
	Failures         int        `json:"health_failures"`
	LastCheckError   string     `json:"last_check_error"`
}

func sourceTx(ctx context.Context, tx *sql.Tx, id int64) (ManagedSource, error) {
	var s ManagedSource
	var checked *int64
	e := tx.QueryRowContext(ctx, "SELECT id,asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision,revision,health_status,checked_at,health_failures,last_check_error FROM asset_sources WHERE id=?", id).Scan(&s.ID, &s.AssetID, &s.ProviderID, &s.URL, &s.Enabled, &s.Approval, &s.Fingerprint, &s.ProviderRevision, &s.Revision, &s.Health, &checked, &s.Failures, &s.LastCheckError)
	if checked != nil {
		v := time.Unix(*checked, 0).UTC()
		s.CheckedAt = &v
	}
	if errors.Is(e, sql.ErrNoRows) {
		e = apperror.NotFound()
	}
	return s, e
}
func (s *Service) ManagedSources(ctx context.Context, assetID int64) ([]ManagedSource, error) {
	tx, e := s.DB.Read.BeginTx(ctx, nil)
	if e != nil {
		return nil, e
	}
	defer tx.Rollback()
	rows, e := tx.QueryContext(ctx, "SELECT id FROM asset_sources WHERE asset_id=? ORDER BY id", assetID)
	if e != nil {
		return nil, e
	}
	ids := []int64{}
	for rows.Next() {
		var id int64
		if e = rows.Scan(&id); e != nil {
			rows.Close()
			return nil, e
		}
		ids = append(ids, id)
	}
	e = rows.Err()
	rows.Close()
	if e != nil {
		return nil, e
	}
	out := []ManagedSource{}
	for _, id := range ids {
		v, e := sourceTx(ctx, tx, id)
		if e != nil {
			return nil, e
		}
		out = append(out, v)
	}
	return out, tx.Commit()
}

type SourceInput struct {
	Revision   int64   `json:"revision"`
	ProviderID int64   `json:"provider_id"`
	URL        *string `json:"url"`
	Enabled    *bool   `json:"enabled"`
	Approval   *string `json:"approval_state"`
	Reviewed   bool    `json:"reviewed"`
	Reason     string  `json:"reason"`
}

func (s *Service) SaveSource(ctx context.Context, id, assetID, actor int64, in SourceInput) (ManagedSource, error) {
	tx, e := s.DB.Write.BeginTx(ctx, nil)
	if e != nil {
		return ManagedSource{}, e
	}
	defer tx.Rollback()
	v := ManagedSource{AssetID: assetID, ProviderID: in.ProviderID, Approval: "pending", Revision: 1}
	var old ManagedSource
	if id > 0 {
		v, e = sourceTx(ctx, tx, id)
		if e != nil {
			return v, e
		}
		old = v
		if in.ProviderID != 0 && in.ProviderID != v.ProviderID {
			return v, apperror.Invalid("已创建来源不能更换提供者")
		}
		if in.Revision < 1 {
			return v, apperror.Invalid("请提供当前revision")
		}
		if in.Revision != v.Revision {
			return v, apperror.Conflict()
		}
	}
	a, e := identity(ctx, tx, v.AssetID)
	if errors.Is(e, sql.ErrNoRows) {
		return v, apperror.NotFound()
	}
	if e != nil {
		return v, e
	}
	p, e := providerTx(ctx, tx, v.ProviderID)
	if e != nil {
		return v, e
	}
	if in.URL != nil {
		v.URL = *in.URL
	}
	if in.Enabled != nil {
		v.Enabled = *in.Enabled
	}
	if in.Approval != nil {
		v.Approval = *in.Approval
	}
	raw, ok := target(p, a, v.URL)
	if !ok {
		return v, apperror.Invalid("文件来源地址不符合已审核主机配置")
	}
	if p.Type != "mirror" && in.URL != nil && *in.URL != raw {
		return v, apperror.Invalid("该来源地址由已收录文件生成，不可改写")
	}
	changed := id > 0 && old.URL != raw
	if changed {
		v.Enabled = false
		v.Approval = "pending"
	}
	if v.Approval != "pending" && v.Approval != "approved" && v.Approval != "rejected" {
		return v, apperror.Invalid("审核状态无效")
	}
	if v.Enabled && v.Approval != "approved" {
		return v, apperror.Invalid("文件来源须先审核")
	}
	approving := v.Approval == "approved" && (id == 0 || old.Approval != "approved")
	enabling := v.Enabled && (id == 0 || !old.Enabled)
	if (approving || enabling) && (!p.Enabled || p.Approval != "approved") {
		return v, apperror.Invalid("提供者尚未启用或审核")
	}
	if (v.Approval == "approved" && (id == 0 || old.Approval != "approved") || v.Enabled && (id == 0 || !old.Enabled)) && (!in.Reviewed || strings.TrimSpace(in.Reason) == "") {
		return v, apperror.Invalid("启用或审核须人工复核并提供原因")
	}
	if len(in.Reason) > 2000 {
		return v, apperror.Invalid("原因过长")
	}
	if id > 0 && (changed || old.Enabled && !v.Enabled || old.Approval == "approved" && v.Approval != "approved") {
		if strings.TrimSpace(in.Reason) == "" {
			return v, apperror.Invalid("变更须说明原因")
		}
		r := a.Resource(p)
		r.Fingerprint = old.Fingerprint
		action := "disable"
		if changed || old.Approval == "approved" && v.Approval != "approved" {
			action = "revoke"
		}
		if e = security.RestrictTx(ctx, tx, security.NewEvent(r, action, in.Reason)); e != nil {
			return v, e
		}
	}
	v.URL = raw
	v.Fingerprint = a.Fingerprint()
	v.ProviderRevision = p.Revision
	if id > 0 {
		v.Revision = old.Revision + 1
		_, e = tx.ExecContext(ctx, `UPDATE asset_sources SET url=?,enabled=?,approval_state=?,asset_fingerprint=?,provider_revision=?,revision=? WHERE id=?`, v.URL, v.Enabled, v.Approval, v.Fingerprint, v.ProviderRevision, v.Revision, id)
	} else {
		var result sql.Result
		result, e = tx.ExecContext(ctx, `INSERT INTO asset_sources(asset_id,provider_id,url,enabled,approval_state,asset_fingerprint,provider_revision) VALUES(?,?,?,?,?,?,?)`, v.AssetID, v.ProviderID, v.URL, v.Enabled, v.Approval, v.Fingerprint, v.ProviderRevision)
		if e == nil {
			v.ID, e = result.LastInsertId()
		}
	}
	if e != nil {
		return v, e
	}
	if e = security.MatchPendingTx(ctx, tx); e != nil {
		return v, e
	}
	v, e = sourceTx(ctx, tx, v.ID)
	if e != nil {
		return v, e
	}
	if e = database.Audit(ctx, tx, actor, "source.save", "source", v.ID, old, v); e != nil {
		return v, e
	}
	return v, tx.Commit()
}
