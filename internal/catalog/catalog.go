package catalog

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/lifei6671/opensource-hub/internal/apperror"
	"github.com/lifei6671/opensource-hub/internal/database"
	"github.com/lifei6671/opensource-hub/internal/editorial"
	"github.com/lifei6671/opensource-hub/internal/media"
	"github.com/lifei6671/opensource-hub/internal/search"
	"github.com/lifei6671/opensource-hub/internal/security"
	"github.com/lifei6671/opensource-hub/internal/upstream/github"
)

type MediaRef struct {
	MediaID   int64  `json:"media_id"`
	Role      string `json:"role"`
	SortOrder int    `json:"sort_order"`
	AltText   string `json:"alt_text"`
}
type Input struct {
	Name        string     `json:"name"`
	NameZH      string     `json:"name_zh"`
	Slug        string     `json:"slug"`
	Tagline     string     `json:"tagline"`
	Description string     `json:"description_md"`
	Kind        string     `json:"kind"`
	Website     string     `json:"website_url"`
	License     string     `json:"license"`
	LicenseURL  string     `json:"license_url"`
	PricingType string     `json:"pricing_type"`
	Featured    bool       `json:"featured"`
	CategoryIDs []int64    `json:"category_ids"`
	TagIDs      []int64    `json:"tag_ids"`
	ArticleIDs  []int64    `json:"article_ids"`
	Aliases     []string   `json:"aliases"`
	Platforms   []string   `json:"platforms"`
	Media       []MediaRef `json:"media"`
}
type App struct {
	ID          int64  `json:"id"`
	ResourceUID string `json:"resource_uid"`
	Input
	Visibility        string              `json:"visibility"`
	ApprovalState     string              `json:"approval_state"`
	Revision          int64               `json:"revision"`
	PublishedAt       *time.Time          `json:"published_at"`
	CreatedAt         time.Time           `json:"created_at"`
	UpdatedAt         time.Time           `json:"updated_at"`
	Upstreams         []github.Repository `json:"upstreams"`
	ImportSuggestions *ImportSuggestions  `json:"import_suggestions,omitempty"`
}
type Service struct {
	DB        *database.DB
	Tokenizer *search.Tokenizer
	GitHub    *github.Client
}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)

func ValidSlug(slug string) bool {
	return len(slug) > 0 && len(slug) <= 100 && slugPattern.MatchString(slug)
}
func ValidURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != "" && u.User == nil
}
func validate(in Input) error {
	if strings.TrimSpace(in.Name) == "" || utf8.RuneCountInString(in.Name) > 200 || !ValidSlug(in.Slug) {
		return apperror.Invalid("名称或 slug 无效，slug 仅使用小写字母、数字和连字符")
	}
	if utf8.RuneCountInString(in.NameZH) > 200 || utf8.RuneCountInString(in.Tagline) > 500 || len(in.Description) > 200000 || len(in.License) > 200 || len(in.Website) > 2000 || len(in.LicenseURL) > 2000 || !ValidURL(in.Website) || !ValidURL(in.LicenseURL) {
		return apperror.Invalid("文本过长或外部地址无效")
	}
	if in.Kind != "software" && in.Kind != "resource" {
		return apperror.Invalid("收录类型无效")
	}
	if in.PricingType != "unknown" && in.PricingType != "free" && in.PricingType != "freemium" && in.PricingType != "paid" {
		return apperror.Invalid("价格类型无效")
	}
	for _, ids := range [][]int64{in.CategoryIDs, in.TagIDs, in.ArticleIDs} {
		seen := map[int64]bool{}
		if len(ids) > 100 {
			return apperror.Invalid("关联数量过多")
		}
		for _, id := range ids {
			if id <= 0 || seen[id] {
				return apperror.Invalid("关联 ID 无效或重复")
			}
			seen[id] = true
		}
	}
	if len(in.Aliases) > 50 || len(in.Media) > 30 || len(in.Platforms) > 7 {
		return apperror.Invalid("关联数量过多")
	}
	seen := map[string]bool{}
	for _, p := range in.Platforms {
		if !strings.Contains("|windows|macos|linux|android|ios|web|unknown|", "|"+p+"|") || p == "" || seen[p] {
			return apperror.Invalid("平台无效或重复")
		}
		seen[p] = true
	}
	seen = map[string]bool{}
	for _, alias := range in.Aliases {
		if strings.TrimSpace(alias) == "" || len(alias) > 200 || seen[alias] {
			return apperror.Invalid("别名无效或重复")
		}
		seen[alias] = true
	}
	icons := 0
	seen = map[string]bool{}
	for _, m := range in.Media {
		key := strconv.FormatInt(m.MediaID, 10) + "/" + m.Role
		if m.MediaID <= 0 || len(m.AltText) > 500 || (m.Role != "icon" && m.Role != "screenshot") || seen[key] {
			return apperror.Invalid("图片关联无效或重复")
		}
		seen[key] = true
		if m.Role == "icon" {
			icons++
		}
	}
	if icons > 1 {
		return apperror.Invalid("软件只能设置一个图标")
	}
	return nil
}
func normalize(in *Input) {
	if in.Kind == "" {
		in.Kind = "software"
	}
	if in.PricingType == "" {
		in.PricingType = "unknown"
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Tagline = strings.TrimSpace(in.Tagline)
}
func (s *Service) Get(ctx context.Context, id int64) (App, error) {
	tx, err := s.DB.Read.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	a, err := load(ctx, tx, id)
	if err != nil {
		return a, err
	}
	return a, tx.Commit()
}
func load(ctx context.Context, tx *sql.Tx, id int64) (App, error) {
	apps, err := loadMany(ctx, tx, []int64{id})
	if err != nil {
		return App{}, err
	}
	return apps[0], nil
}
func loadMany(ctx context.Context, tx *sql.Tx, ids []int64) ([]App, error) {
	apps := make([]App, len(ids))
	if len(ids) == 0 {
		return apps, nil
	}
	args := make([]any, len(ids))
	positions := make(map[int64]int, len(ids))
	marks := make([]string, len(ids))
	for i, id := range ids {
		args[i] = id
		marks[i] = "?"
		positions[id] = i
	}
	in := " IN (" + strings.Join(marks, ",") + ")"
	rows, err := tx.QueryContext(ctx, `SELECT id,resource_uid,slug,name,name_zh,tagline,description_md,kind,website_url,license,license_url,pricing_type,visibility,approval_state,revision,featured,published_at,created_at,updated_at FROM apps WHERE id`+in, args...)
	if err != nil {
		return nil, err
	}
	found := 0
	for rows.Next() {
		var a App
		var featured int
		var published sql.NullInt64
		var created, updated int64
		if err = rows.Scan(&a.ID, &a.ResourceUID, &a.Slug, &a.Name, &a.NameZH, &a.Tagline, &a.Description, &a.Kind, &a.Website, &a.License, &a.LicenseURL, &a.PricingType, &a.Visibility, &a.ApprovalState, &a.Revision, &featured, &published, &created, &updated); err != nil {
			rows.Close()
			return nil, err
		}
		a.Featured = featured == 1
		a.CreatedAt = time.Unix(created, 0).UTC()
		a.UpdatedAt = time.Unix(updated, 0).UTC()
		if published.Valid {
			v := time.Unix(published.Int64, 0).UTC()
			a.PublishedAt = &v
		}
		a.CategoryIDs = []int64{}
		a.TagIDs = []int64{}
		a.ArticleIDs = []int64{}
		a.Aliases = []string{}
		a.Platforms = []string{}
		a.Media = []MediaRef{}
		a.Upstreams = []github.Repository{}
		apps[positions[a.ID]] = a
		found++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	if found != len(ids) {
		return nil, apperror.NotFound()
	}
	for table, column := range map[string]string{"app_categories": "category_id", "app_tags": "tag_id", "app_articles": "article_id"} {
		rows, err = tx.QueryContext(ctx, "SELECT app_id,"+column+" FROM "+table+" WHERE app_id"+in+" ORDER BY app_id,"+column, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, n int64
			if err = rows.Scan(&id, &n); err != nil {
				rows.Close()
				return nil, err
			}
			a := &apps[positions[id]]
			switch table {
			case "app_categories":
				a.CategoryIDs = append(a.CategoryIDs, n)
			case "app_tags":
				a.TagIDs = append(a.TagIDs, n)
			case "app_articles":
				a.ArticleIDs = append(a.ArticleIDs, n)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	for table, column := range map[string]string{"app_aliases": "alias", "app_platforms": "platform"} {
		rows, err = tx.QueryContext(ctx, "SELECT app_id,"+column+" FROM "+table+" WHERE app_id"+in+" ORDER BY app_id,"+column, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			var value string
			if err = rows.Scan(&id, &value); err != nil {
				rows.Close()
				return nil, err
			}
			a := &apps[positions[id]]
			if table == "app_aliases" {
				a.Aliases = append(a.Aliases, value)
			} else {
				a.Platforms = append(a.Platforms, value)
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	rows, err = tx.QueryContext(ctx, "SELECT app_id,media_id,role,sort_order,alt_text FROM app_media WHERE app_id"+in+" ORDER BY app_id,sort_order,media_id", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var m MediaRef
		if err = rows.Scan(&id, &m.MediaID, &m.Role, &m.SortOrder, &m.AltText); err != nil {
			rows.Close()
			return nil, err
		}
		a := &apps[positions[id]]
		a.Media = append(a.Media, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	rows, err = tx.QueryContext(ctx, "SELECT app_id,external_id,owner,repository,repository_url,stars,upstream_state FROM app_upstreams WHERE app_id"+in+" ORDER BY app_id,id", args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var r github.Repository
		var state string
		if err = rows.Scan(&id, &r.ID, &r.Owner, &r.Name, &r.URL, &r.Stars, &state); err != nil {
			rows.Close()
			return nil, err
		}
		r.Archived = state == "archived"
		a := &apps[positions[id]]
		a.Upstreams = append(a.Upstreams, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return apps, nil
}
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
func setRelations(ctx context.Context, tx *sql.Tx, id int64, in Input) error {
	rows, err := tx.QueryContext(ctx, "SELECT media_id FROM app_media WHERE app_id=?", id)
	if err != nil {
		return err
	}
	var oldMedia []int64
	for rows.Next() {
		var mediaID int64
		if err = rows.Scan(&mediaID); err != nil {
			rows.Close()
			return err
		}
		oldMedia = append(oldMedia, mediaID)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, table := range []string{"app_categories", "app_tags", "app_articles", "app_aliases", "app_platforms", "app_media"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE app_id=?", id); err != nil {
			return err
		}
	}
	for table, ids := range map[string][]int64{"app_categories": in.CategoryIDs, "app_tags": in.TagIDs, "app_articles": in.ArticleIDs} {
		column := map[string]string{"app_categories": "category_id", "app_tags": "tag_id", "app_articles": "article_id"}[table]
		for _, n := range ids {
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+"(app_id,"+column+") VALUES(?,?)", id, n); err != nil {
				return err
			}
		}
	}
	for table, values := range map[string][]string{"app_aliases": in.Aliases, "app_platforms": in.Platforms} {
		column := map[string]string{"app_aliases": "alias", "app_platforms": "platform"}[table]
		for _, v := range values {
			if _, err := tx.ExecContext(ctx, "INSERT INTO "+table+"(app_id,"+column+") VALUES(?,?)", id, v); err != nil {
				return err
			}
		}
	}
	for _, m := range in.Media {
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM media WHERE id=? AND deleted_at IS NULL", m.MediaID).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return apperror.Invalid("图片不存在或已移除")
		}
		if _, err := tx.ExecContext(ctx, "INSERT INTO app_media VALUES(?,?,?,?,?)", id, m.MediaID, m.Role, m.SortOrder, m.AltText); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE media SET unreferenced_at=NULL WHERE id=?", m.MediaID); err != nil {
			return err
		}
	}
	return media.RefreshReferenceTx(ctx, tx, oldMedia...)
}
func (s *Service) createTx(ctx context.Context, tx *sql.Tx, in Input, actor int64) (int64, error) {
	normalize(&in)
	if err := validate(in); err != nil {
		return 0, err
	}
	now := time.Now().Unix()
	result, err := tx.ExecContext(ctx, `INSERT INTO apps(resource_uid,slug,name,name_zh,tagline,description_md,kind,website_url,license,license_url,pricing_type,featured,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, uuid.NewString(), in.Slug, in.Name, in.NameZH, in.Tagline, in.Description, in.Kind, in.Website, in.License, in.LicenseURL, in.PricingType, in.Featured, now, now)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	if err = setRelations(ctx, tx, id, in); err != nil {
		return 0, err
	}
	if err = Audit(ctx, tx, actor, "app.create", "app", id, nil, in); err != nil {
		return 0, err
	}
	return id, nil
}
func (s *Service) Create(ctx context.Context, in Input, actor int64) (App, error) {
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	id, err := s.createTx(ctx, tx, in, actor)
	if err != nil {
		return App{}, err
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return App{}, err
	}
	if err = tx.Commit(); err != nil {
		return App{}, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Update(ctx context.Context, id, revision int64, patch map[string]json.RawMessage, actor int64) (App, error) {
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	before, err := load(ctx, tx, id)
	if err != nil {
		return App{}, err
	}
	if before.Revision != revision {
		return App{}, apperror.Conflict()
	}
	b, _ := json.Marshal(before.Input)
	var fields map[string]json.RawMessage
	json.Unmarshal(b, &fields)
	for key, value := range patch {
		if key == "revision" {
			continue
		}
		if _, ok := fields[key]; !ok {
			return App{}, apperror.Invalid("不支持修改字段：" + key)
		}
		if string(value) == "null" {
			return App{}, apperror.Invalid("字段不能为 null")
		}
		fields[key] = value
	}
	b, _ = json.Marshal(fields)
	var in Input
	if err = json.Unmarshal(b, &in); err != nil {
		return App{}, apperror.Invalid("字段类型无效")
	}
	normalize(&in)
	if err = validate(in); err != nil {
		return App{}, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE apps SET slug=?,name=?,name_zh=?,tagline=?,description_md=?,kind=?,website_url=?,license=?,license_url=?,pricing_type=?,featured=?,revision=revision+1,updated_at=? WHERE id=? AND revision=?`, in.Slug, in.Name, in.NameZH, in.Tagline, in.Description, in.Kind, in.Website, in.License, in.LicenseURL, in.PricingType, in.Featured, time.Now().Unix(), id, revision)
	if err != nil {
		return App{}, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return App{}, err
	}
	if n != 1 {
		return App{}, apperror.Conflict()
	}
	if before.Slug != in.Slug {
		if _, err = tx.ExecContext(ctx, "INSERT INTO app_slug_aliases(slug,app_id) VALUES(?,?)", before.Slug, id); err != nil {
			return App{}, err
		}
	}
	if err = setRelations(ctx, tx, id, in); err != nil {
		return App{}, err
	}
	if before.Visibility == "published" {
		if err = validatePublish(ctx, tx, id, in); err != nil {
			return App{}, err
		}
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return App{}, err
	}
	if err = s.Tokenizer.IndexAppTx(ctx, tx, id); err != nil {
		return App{}, err
	}
	if err = Audit(ctx, tx, actor, "app.update", "app", id, before.Input, in); err != nil {
		return App{}, err
	}
	if err = tx.Commit(); err != nil {
		return App{}, err
	}
	return s.Get(ctx, id)
}
func validatePublish(ctx context.Context, tx *sql.Tx, id int64, in Input) error {
	if strings.TrimSpace(in.Tagline) == "" || len(in.CategoryIDs) == 0 {
		return apperror.Invalid("发布前请填写简介并选择分类")
	}
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM app_upstreams WHERE app_id=? AND upstream_state IN ('active','archived')", id).Scan(&n); err != nil {
		return err
	}
	if n == 0 {
		return apperror.Invalid("发布前需要有效的已验证上游仓库")
	}
	return nil
}
func (s *Service) State(ctx context.Context, id, revision int64, state string, reviewed bool, reason string, actor int64) (App, error) {
	if len(reason) > 2000 {
		return App{}, apperror.Invalid("原因不能超过 2000 字节")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return App{}, err
	}
	defer tx.Rollback()
	before, err := load(ctx, tx, id)
	if err != nil {
		return App{}, err
	}
	if before.Revision != revision {
		return App{}, apperror.Conflict()
	}
	if state == "published" {
		if before.Visibility == "blocked" {
			return App{}, apperror.Forbidden("请先明确解除下架限制")
		}
		if !reviewed {
			return App{}, apperror.Invalid("请确认已审核软件内容与来源")
		}
		if err = validatePublish(ctx, tx, id, before.Input); err != nil {
			return App{}, err
		}
	}
	if state == "blocked" {
		if strings.TrimSpace(reason) == "" {
			return App{}, apperror.Invalid("请填写下架原因")
		}
		identities := []string{""}
		for _, repo := range before.Upstreams {
			identities = append(identities, repo.ID)
		}
		for _, repositoryID := range identities {
			e := security.NewEvent(security.Resource{Kind: "app", UID: before.ResourceUID, RepositoryID: repositoryID}, "block", reason)
			if err = security.RestrictTx(ctx, tx, e); err != nil {
				return App{}, err
			}
		}
	} else {
		if before.Visibility == "blocked" && state != "draft" {
			return App{}, apperror.Forbidden("已下架软件不能直接更改公开状态")
		}
		if before.Visibility == "blocked" && (!reviewed || strings.TrimSpace(reason) == "") {
			return App{}, apperror.Invalid("解除下架需要明确复核及原因")
		}
		approval := before.ApprovalState
		if state == "published" {
			approval = "approved"
		}
		if before.Visibility == "blocked" {
			approval = "pending"
		}
		if _, err = tx.ExecContext(ctx, "UPDATE apps SET visibility=?,approval_state=?,revision=revision+1,published_at=CASE WHEN ?='published' THEN coalesce(published_at,?) ELSE published_at END,updated_at=? WHERE id=? AND revision=?", state, approval, state, time.Now().Unix(), time.Now().Unix(), id, revision); err != nil {
			return App{}, err
		}
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return App{}, err
	}
	if err = s.Tokenizer.IndexAppTx(ctx, tx, id); err != nil {
		return App{}, err
	}
	if err = Audit(ctx, tx, actor, "app."+state, "app", id, map[string]any{"visibility": before.Visibility, "revision": before.Revision}, map[string]any{"visibility": state, "reviewed": reviewed, "reason": reason}); err != nil {
		return App{}, err
	}
	if err = tx.Commit(); err != nil {
		return App{}, err
	}
	return s.Get(ctx, id)
}
func (s *Service) Import(ctx context.Context, raw string, actor int64) (App, bool, error) {
	repo, err := s.GitHub.GetRepository(ctx, raw)
	if err != nil {
		return App{}, false, err
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return App{}, false, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRowContext(ctx, "SELECT app_id FROM app_upstreams WHERE provider='github' AND external_id=?", repo.ID).Scan(&id)
	if err == nil {
		if err = refreshUpstreamTx(ctx, tx, repo, actor); err != nil {
			return App{}, false, err
		}
		if err = tx.Commit(); err != nil {
			return App{}, false, err
		}
		a, err := s.Get(ctx, id)
		return a, false, err
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return App{}, false, err
	}
	slug := strings.ToLower(repo.Name)
	if !ValidSlug(slug) {
		slug = "github-" + repo.ID
	}
	var n int
	if err = tx.QueryRowContext(ctx, "SELECT (SELECT count(*) FROM apps WHERE slug=?)+(SELECT count(*) FROM app_slug_aliases WHERE slug=?)", slug, slug).Scan(&n); err != nil {
		return App{}, false, err
	}
	if n > 0 {
		slug = "github-" + repo.ID
	}
	website := repo.Website
	if !ValidURL(website) {
		website = ""
	}
	tagline := []rune(repo.Description)
	if len(tagline) > 500 {
		tagline = tagline[:500]
	}
	id, err = s.createTx(ctx, tx, Input{Name: repo.Name, Slug: slug, Tagline: string(tagline), License: repo.License, Website: website}, actor)
	if err != nil {
		return App{}, false, err
	}
	state := "active"
	if repo.Archived {
		state = "archived"
	}
	now := time.Now().Unix()
	result, err := tx.ExecContext(ctx, "INSERT INTO app_upstreams(app_id,provider,external_id,owner,repository,repository_url,stars,upstream_state,next_sync_at) VALUES(?,'github',?,?,?,?,?,?,?)", id, repo.ID, repo.Owner, repo.Name, repo.URL, repo.Stars, state, now)
	if err != nil {
		return App{}, false, err
	}
	upstreamID, err := result.LastInsertId()
	if err != nil {
		return App{}, false, err
	}
	priority := github.Recent
	if github.Priority(ctx) >= github.History {
		priority = github.History
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO sync_jobs(upstream_id,kind,state,next_run_at,created_at,updated_at,priority) VALUES(?,'releases','pending',?,?,?,?)", upstreamID, now, now, now, priority); err != nil {
		return App{}, false, err
	}
	if err = security.MatchPendingTx(ctx, tx); err != nil {
		return App{}, false, err
	}
	if err = tx.Commit(); err != nil {
		return App{}, false, err
	}
	a, err := s.Get(ctx, id)
	if err == nil && github.Priority(ctx) < github.History {
		a.ImportSuggestions, err = s.suggestImport(ctx, repo)
		// The repository is already committed; recognition failure must not disguise that success.
		if err != nil && a.ImportSuggestions != nil && len(a.ImportSuggestions.Warnings) == 0 {
			a.ImportSuggestions.Warnings = append(a.ImportSuggestions.Warnings, "分类和标签识别暂不可用，请手动选择。")
		}
		a.ImportSuggestions.Failure = err
		return a, true, nil
	}
	return a, true, err
}
func (s *Service) Delete(ctx context.Context, id, revision, actor int64, confirmed bool) error {
	if !confirmed {
		return apperror.Invalid("删除草稿需要明确确认")
	}
	tx, err := s.DB.Write.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	a, err := load(ctx, tx, id)
	if err != nil {
		return err
	}
	if a.Revision != revision {
		return apperror.Conflict()
	}
	if a.Visibility != "draft" {
		return apperror.Forbidden("只有草稿可以删除")
	}
	var n int
	for _, q := range []string{"SELECT count(*) FROM releases WHERE app_id=?", "SELECT count(*) FROM collection_apps WHERE app_id=?", "SELECT count(*) FROM app_alternatives WHERE app_id=?"} {
		if err = tx.QueryRowContext(ctx, q, id).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return apperror.Conflict()
		}
	}
	if err = setRelations(ctx, tx, id, Input{}); err != nil {
		return err
	}
	for _, q := range []string{"DELETE FROM sync_http_cache WHERE upstream_id IN (SELECT id FROM app_upstreams WHERE app_id=?)", "DELETE FROM sync_jobs WHERE upstream_id IN (SELECT id FROM app_upstreams WHERE app_id=?)", "DELETE FROM app_upstreams WHERE app_id=?", "DELETE FROM app_slug_aliases WHERE app_id=?", "DELETE FROM daily_app_stats WHERE app_id=?", "DELETE FROM app_search WHERE rowid=?", "DELETE FROM apps WHERE id=?"} {
		if _, err = tx.ExecContext(ctx, q, id); err != nil {
			return err
		}
	}
	if err = Audit(ctx, tx, actor, "app.delete", "app", id, a, nil); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Service) Preview(ctx context.Context, id int64) (string, error) {
	a, err := s.Get(ctx, id)
	if err != nil {
		return "", err
	}
	return editorial.Render(a.Description)
}
