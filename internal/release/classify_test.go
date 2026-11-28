package release

import "testing"

func TestPrismReleaseFilenameClassification(t *testing.T) {
	for _, tc := range []struct{ name, platform, arch, kind string }{
		{"Prism_1.2.9_x64-setup.exe", "windows", "x64", "installer"},
		{"Prism_1.2.9_x64_en-US.msi", "windows", "x64", "installer"},
		{"Prism-1.2.9-windows-x64-portable.zip", "windows", "x64", "portable"},
		{"Prism_1.2.9_aarch64.app.tar.gz", "macos", "arm64", "archive"},
		{"Prism_1.2.9_x64.app.tar.gz", "macos", "x64", "archive"},
		{"Prism_1.2.9_aarch64.dmg", "macos", "arm64", "installer"},
		{"Prism_1.2.9_amd64.AppImage", "linux", "x64", "installer"},
		{"Prism-1.2.9-1.x86_64.rpm", "linux", "x64", "installer"},
		{"SHA256SUMS.txt", "unknown", "unknown", "checksum"},
		{"prism-chromium.zip", "unknown", "unknown", "archive"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Classify(tc.name, nil)
			if got.Platform != tc.platform || got.Architecture != tc.arch || got.PackageType != tc.kind {
				t.Fatalf("unexpected classification: %+v", got)
			}
		})
	}
	if got := Classify("linux-x64-setup.exe", nil); got.Platform != "unknown" {
		t.Fatal("conflicting platform hints must stay unknown", got)
	}
}

func TestFilenameClassification(t *testing.T) {
	for _, tc := range []struct{ name, p, a, k string }{{"tool-win-x64-setup.exe", "windows", "x64", "installer"}, {"tool-darwin-aarch64.dmg", "macos", "arm64", "installer"}, {"tool-linux-amd64.deb", "linux", "x64", "installer"}, {"tool-universal.dmg", "macos", "universal", "installer"}, {"tool-linux-x86_64.tar.gz", "linux", "x64", "archive"}, {"tool-linux-x86-64.deb", "linux", "x64", "installer"}, {"checksums.txt", "unknown", "unknown", "checksum"}, {"tool.zip", "unknown", "unknown", "archive"}, {"tool-win-linux-x64.zip", "unknown", "x64", "archive"}, {"tool-arm64-debug.zip", "unknown", "arm64", "debug"}, {"tool-x86.msi", "windows", "x86", "installer"}, {"tool.exe", "unknown", "unknown", "other"}} {
		t.Run(tc.name, func(t *testing.T) {
			c := Classify(tc.name, nil)
			if c.Platform != tc.p || c.Architecture != tc.a || c.PackageType != tc.k {
				t.Fatalf("got %+v", c)
			}
		})
	}
	c := Classify("tool.zip", []Rule{{Pattern: `^tool\.zip$`, Platform: "windows", Architecture: "arm64", PackageType: "portable"}})
	if c.Source != "project_rule" || c.Architecture != "arm64" {
		t.Fatal("project rule not preferred", c)
	}
}
