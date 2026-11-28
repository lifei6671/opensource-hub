package stats

import (
	"github.com/lifei6671/opensource-hub/internal/testutil"
	"testing"
)

func TestReportsDoNotDoubleCountDimensionsAndFillZeroDays(t *testing.T) {
	db := testutil.DB(t)
	_, e := db.Write.Exec(`INSERT INTO apps(id,resource_uid,slug,name,created_at,updated_at) VALUES(1,'test','one','One',1,1);INSERT INTO daily_site_stats VALUES('2026-11-27','page_view',100),('2026-11-27','download_click',10);INSERT INTO daily_app_stats VALUES('2026-11-27',1,'page_view',30),('2026-11-27',1,'download_click',4);`)
	if e != nil {
		t.Fatal(e)
	}
	r, e := ReadReport(t.Context(), db, "2026-11-26", "2026-11-28", 0)
	if e != nil || r.Views != 100 || r.Clicks != 10 || len(r.Days) != 3 || r.Days[0].Views != 0 || len(r.Apps) != 1 || r.Apps[0].Clicks != 4 {
		t.Fatal(r, e)
	}
	r, e = ReadReport(t.Context(), db, "2026-11-26", "2026-11-28", 1)
	if e != nil || r.Views != 30 || r.Clicks != 4 {
		t.Fatal(r, e)
	}
	if _, e = ReadReport(t.Context(), db, "2026-01-01", "2026-11-28", 0); e == nil {
		t.Fatal("unbounded date range")
	}
}
