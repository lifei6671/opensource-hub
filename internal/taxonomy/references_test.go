package taxonomy

import (
	"reflect"
	"testing"

	"github.com/lifei6671/opensource-hub/internal/testutil"
)

func TestReferencesKeepCategoryHierarchyAndIndependentTagOrder(t *testing.T) {
	db := testutil.DB(t)
	s := Service{DB: db}
	categories, tags, e := s.References(t.Context())
	if e != nil || categories == nil || tags == nil || len(categories) != 0 || len(tags) != 0 {
		t.Fatal(categories, tags, e)
	}
	if _, e = db.Write.Exec(`INSERT INTO categories(id,parent_id,name,slug,sort_order,revision) VALUES(1,NULL,'Z Root','root',20,4),(2,1,'A Child','child',10,2);INSERT INTO tags(id,name,slug,revision) VALUES(1,'Z Tag','z-tag',9),(2,'A Tag','a-tag',3)`); e != nil {
		t.Fatal(e)
	}
	categories, tags, e = s.References(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	wantCategories, e := s.List(t.Context(), "categories")
	if e != nil {
		t.Fatal(e)
	}
	wantTags, e := s.List(t.Context(), "tags")
	if e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(categories, wantCategories) || !reflect.DeepEqual(tags, wantTags) {
		t.Fatal("reference list changed public ordering/fields", categories, tags)
	}
	if categories[0].ID != 2 || categories[0].ParentID == nil || *categories[0].ParentID != 1 || categories[1].Revision != 4 || tags[0].ID != 2 || tags[0].SortOrder != 0 || tags[0].ParentID != nil {
		t.Fatal(categories, tags)
	}
}
