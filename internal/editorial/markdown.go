package editorial

import (
	"bytes"
	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
)

// Raw HTML remains disabled; generated markup is sanitized and remote images omitted.
func Render(markdown string) (string, error) {
	var out bytes.Buffer
	if err := goldmark.Convert([]byte(markdown), &out); err != nil {
		return "", err
	}
	// Markdown image syntax is not a media import pathway; omit tracking images.
	imageFree := bluemonday.NewPolicy()
	imageFree.AllowElements("p", "br", "a", "strong", "em", "del", "code", "pre", "blockquote", "ul", "ol", "li", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "table", "thead", "tbody", "tr", "th", "td")
	imageFree.AllowAttrs("href", "title", "rel").OnElements("a")
	imageFree.AllowURLSchemes("http", "https")
	imageFree.RequireNoFollowOnLinks(true)
	imageFree.RequireNoReferrerOnLinks(true)
	return imageFree.Sanitize(out.String()), nil
}
