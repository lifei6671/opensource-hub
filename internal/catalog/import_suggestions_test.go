package catalog

import "testing"

func TestImportTaxonMatching(t *testing.T) {
	for _, tc := range []struct {
		name, slug, text string
		want             bool
	}{
		{"下载工具", "download", "A multi-threaded download manager", true},
		{"终端", "terminal", "Fast terminal-emulator", true},
		{"本地 AI 工具", "local-ai", "local-llm inference", true},
		{"笔记", "notes", "一个离线笔记应用", true},
		{"AI", "ai", "An email client for Thailand", false},
		{"Go", "go", "Google tooling", false},
		{"通讯与社交", "communication", "A secure messenger", false},
		{"下载工具", "download", "Simple image editor", false},
	} {
		t.Run(tc.name+tc.text, func(t *testing.T) {
			if got := matchesImportTaxon(tc.name, tc.slug, tc.text); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
