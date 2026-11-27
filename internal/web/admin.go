package web

import (
	"github.com/gin-gonic/gin"
	adminassets "github.com/lifei6671/opensource-hub/web/admin"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

func registerAdmin(r *gin.Engine) {
	files, err := fs.Sub(adminassets.Files, "dist")
	if err != nil {
		panic(err)
	}
	r.GET("/admin", func(c *gin.Context) { c.Redirect(http.StatusTemporaryRedirect, "/admin/") })
	r.GET("/admin/*asset", func(c *gin.Context) {
		c.Header("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self' https: data:; connect-src 'self'; object-src 'none'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		name := strings.TrimPrefix(c.Param("asset"), "/")
		if name == "" {
			name = "index.html"
		}
		if !fs.ValidPath(name) {
			c.Status(404)
			return
		}
		if _, err := fs.Stat(files, name); err != nil {
			if strings.HasPrefix(name, "assets/") || path.Ext(name) != "" {
				c.Status(404)
				return
			}
			name = "index.html"
		}
		// Hashed assets are immutable; HTML and management data always bypass caches.
		if strings.HasPrefix(name, "assets/") {
			c.Header("Cache-Control", "public,max-age=31536000,immutable")
		}
		if name == "index.html" {
			c.FileFromFS("/", http.FS(files))
		} else {
			c.FileFromFS("/"+name, http.FS(files))
		}
	})
}
