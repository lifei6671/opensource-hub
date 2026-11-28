package release

import (
	"path"
	"regexp"
	"strings"
)

type Classification struct {
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	Format       string `json:"format"`
	PackageType  string `json:"package_type"`
	Source       string `json:"classification_source"`
}
type Rule struct {
	ID                                           int64
	Pattern, Platform, Architecture, PackageType string
	Priority                                     int
}

func matches(s, expression string) bool {
	return regexp.MustCompile(`(?:^|[^a-z0-9])(?:` + expression + `)(?:$|[^a-z0-9])`).MatchString(s)
}
func Classify(filename string, rules []Rule) Classification {
	s := strings.ToLower(filename)
	c := Classification{Platform: "unknown", Architecture: "unknown", PackageType: "other", Source: "generic_rule"}
	c.Format = strings.TrimPrefix(path.Ext(s), ".")
	for _, ext := range []string{"tar.gz", "tar.xz", "tar.bz2", "tar.zst"} {
		if strings.HasSuffix(s, "."+ext) {
			c.Format = ext
			break
		}
	}
	switch {
	case matches(s, "sha(?:256|512|1)(?:sums?)?|md5(?:sums?)?|checksums?") || c.Format == "sha256" || c.Format == "sha512":
		c.PackageType = "checksum"
	case c.Format == "asc" || c.Format == "sig" || c.Format == "minisig":
		c.PackageType = "signature"
	case matches(s, "debug|symbols|pdb") || c.Format == "pdb":
		c.PackageType = "debug"
	case matches(s, "source|src"):
		c.PackageType = "source"
	case c.Format == "msi" || c.Format == "msix" || c.Format == "dmg" || c.Format == "pkg" || c.Format == "deb" || c.Format == "rpm" || c.Format == "apk" || c.Format == "appimage":
		c.PackageType = "installer"
	case c.Format == "exe" && matches(s, "setup|install|installer"):
		c.PackageType = "installer"
	case matches(s, "portable"):
		c.PackageType = "portable"
	case c.Format == "zip" || c.Format == "tar" || strings.HasPrefix(c.Format, "tar.") || c.Format == "7z" || c.Format == "rar":
		c.PackageType = "archive"
	}
	platforms := []string{}
	for _, p := range []struct{ name, pattern string }{{"windows", "windows|win|win32|win64"}, {"macos", "darwin|macos|mac|osx"}, {"linux", "linux|ubuntu|debian|fedora"}, {"android", "android"}, {"ios", "ios"}} {
		if matches(s, p.pattern) {
			platforms = append(platforms, p.name)
		}
	}
	implied := ""
	switch c.Format {
	case "dmg", "pkg":
		implied = "macos"
	case "msi", "msix":
		implied = "windows"
	case "deb", "rpm", "appimage":
		implied = "linux"
	case "apk":
		implied = "android"
	}
	if c.Format == "exe" && c.PackageType == "installer" {
		implied = "windows"
	}
	if strings.HasSuffix(s, ".app.tar.gz") {
		implied = "macos"
	}
	if implied != "" {
		found := false
		for _, p := range platforms {
			found = found || p == implied
		}
		if !found {
			platforms = append(platforms, implied)
		}
	}
	if len(platforms) == 1 {
		c.Platform = platforms[0]
	}
	arches := []string{}
	for _, a := range []struct{ name, pattern string }{{"x64", "x86[_-]64|amd64|x64"}, {"arm64", "aarch64|arm64"}, {"x86", "i[3-6]86|x86|ia32"}, {"armv7", "armv7|armhf"}, {"universal", "universal|universal2"}} {
		pattern := a.pattern
		if a.name == "x86" {
			without64 := strings.NewReplacer("x86_64", "amd64", "x86-64", "amd64").Replace(s)
			if matches(without64, pattern) {
				arches = append(arches, a.name)
			}
		} else if matches(s, pattern) {
			arches = append(arches, a.name)
		}
	}
	if len(arches) == 1 {
		c.Architecture = arches[0]
	}
	for _, r := range rules {
		re, e := regexp.Compile(r.Pattern)
		if e == nil && re.MatchString(filename) {
			c.Platform = r.Platform
			c.Architecture = r.Architecture
			c.PackageType = r.PackageType
			c.Source = "project_rule"
			break
		}
	}
	if c.Platform == "unknown" && c.Architecture == "unknown" && c.PackageType == "other" {
		c.Source = "unknown"
	}
	return c
}
