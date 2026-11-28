package catalog

import (
	"reflect"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestListBatchPreservesOrderAndAssociations(t *testing.T) {
	db := testutil.DB(t)
	s := Service{DB: db}
	_, e := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,visibility,approval_state,featured,revision,created_at,updated_at,published_at) VALUES(10,'uid10','ten','Ten','published','approved',1,7,1,2,3),(30,'uid30','thirty','Thirty','published','approved',0,2,3,4,NULL);
INSERT INTO categories(id,name,slug) VALUES(1,'One','one'),(2,'Two','two');INSERT INTO tags(id,name,slug) VALUES(1,'Tag','tag');
INSERT INTO media(id,object_key,sha256,content_type,size_bytes,width,height,created_at) VALUES(1,'icons/one.png','hash','image/png',10,1,1,1),(2,'screenshots/two.png','hash2','image/png',20,2,2,2);
INSERT INTO articles(id,title,url) VALUES(1,'Article','https://example.com/article');
INSERT INTO app_categories VALUES(10,2),(10,1);INSERT INTO app_tags VALUES(30,1);INSERT INTO app_articles VALUES(10,1,0);
INSERT INTO app_aliases VALUES(10,'Zed'),(10,'Alias');INSERT INTO app_platforms VALUES(10,'windows'),(10,'linux');
INSERT INTO app_media VALUES(10,2,'screenshot',0,'Screenshot'),(10,1,'icon',1,'Icon');
INSERT INTO app_upstreams(id,app_id,provider,external_id,owner,repository,repository_url,upstream_state) VALUES(1,10,'github','11','o','one','https://github.com/o/one','archived'),(2,10,'github','12','o','two','https://github.com/o/two','active');`)
	if e != nil {
		t.Fatal(e)
	}
	items, total, e := s.List(t.Context(), Filter{Public: true, Page: 1, PageSize: 24})
	if e != nil || total != 2 || len(items) != 2 || items[0].ID != 30 || items[1].ID != 10 {
		t.Fatal(items, total, e)
	}
	a := items[1]
	if !reflect.DeepEqual(a.CategoryIDs, []int64{1, 2}) || !reflect.DeepEqual(a.ArticleIDs, []int64{1}) || !reflect.DeepEqual(a.Aliases, []string{"Alias", "Zed"}) || !reflect.DeepEqual(a.Platforms, []string{"linux", "windows"}) || a.Revision != 7 || !a.Featured || a.PublishedAt == nil || a.PublishedAt.Unix() != 3 || a.UpdatedAt.Unix() != 2 {
		t.Fatal(a)
	}
	if len(a.Media) != 2 || a.Media[0].MediaID != 2 || a.Media[1].MediaID != 1 || len(a.Upstreams) != 2 || a.Upstreams[0].ID != "11" || !a.Upstreams[0].Archived || a.Upstreams[1].Archived {
		t.Fatal(a)
	}
	if items[0].CategoryIDs == nil || items[0].Aliases == nil || items[0].Media == nil || items[0].ArticleIDs == nil || items[0].PublishedAt != nil || !reflect.DeepEqual(items[0].TagIDs, []int64{1}) {
		t.Fatal("empty arrays or associations changed", items[0])
	}
}
