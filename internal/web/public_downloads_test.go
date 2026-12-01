package web

import (
	"testing"

	"github.com/lifei6671/opensource-hub/internal/download"
	"github.com/lifei6671/opensource-hub/internal/site"
)

func TestPrimaryDownloadRequiresCompleteUnambiguousSelection(t *testing.T) {
	asset := func(name, architecture, format string) site.Asset {
		return site.Asset{Filename: name, Platform: "macos", Architecture: architecture, Format: format, PackageType: "installer", Recommended: true, Sources: []download.Source{{Href: "/download/" + name, Type: "official"}}}
	}
	arm := asset("a-arm64.dmg", "arm64", "dmg")
	intel := asset("z-x64.dmg", "x64", "dmg")
	universal := asset("z-universal.dmg", "universal", "dmg")
	for _, test := range []struct {
		name  string
		files []site.Asset
		total int
		want  string
	}{
		{"universal beats a filename-sorted dedicated chip", []site.Asset{arm, universal}, 2, "/download/z-universal.dmg"},
		{"multiple dedicated chips require selection", []site.Asset{arm, intel}, 2, ""},
		{"incomplete page cannot prove a unique chip", []site.Asset{arm}, 25, ""},
		{"complete unique chip keeps eligible download", []site.Asset{intel}, 1, "/download/z-x64.dmg"},
	} {
		t.Run(test.name, func(t *testing.T) {
			page := publicPage{DownloadsOpen: true, Platform: "macos", Assets: test.files, AssetTotal: test.total}
			prepareDownloads(&page)
			got := ""
			if page.PrimaryDownload != nil {
				got = page.PrimaryDownload.Href
			}
			if got != test.want {
				t.Fatalf("primary=%q want=%q", got, test.want)
			}
		})
	}
}
