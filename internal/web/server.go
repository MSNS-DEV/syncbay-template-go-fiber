// Package web is the HTTP layer: Fiber app, middleware, HTML pages and the JSON API.
package web

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/filesystem"
	"github.com/gofiber/fiber/v2/middleware/limiter"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/clicks"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/config"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

//go:embed templates/*.html
var templateFiles embed.FS

//go:embed static
var staticFiles embed.FS

// AssetVersion is appended to static asset URLs so browsers fetch new files after an upgrade.
const AssetVersion = "1.0.0"

// Deps are the server's collaborators.
type Deps struct {
	Config config.Config
	Store  *store.Store
	Clicks *clicks.Recorder
	Log    *slog.Logger
	Now    func() time.Time // defaults to time.Now
}

type server struct {
	Deps
	pages      map[string]*template.Template
	brand      brandView
	logoOrigin string
}

type brandView struct {
	Name    string
	LogoURL string
	Primary string
	OnBrand string // text colour readable on Primary
}

// New builds the Fiber app with every route and middleware.
func New(d Deps) (*fiber.App, error) {
	if d.Now == nil {
		d.Now = time.Now
	}
	s := &server{Deps: d, pages: map[string]*template.Template{}}
	s.brand = brandView{Name: d.Config.BrandName, LogoURL: d.Config.BrandLogoURL, Primary: d.Config.BrandPrimary,
		OnBrand: readableOn(d.Config.BrandPrimary)}
	if d.Config.BrandLogoURL != "" {
		if u, err := url.Parse(d.Config.BrandLogoURL); err == nil {
			s.logoOrigin = u.Scheme + "://" + u.Host
		}
	}
	for _, page := range []string{"home", "created", "stats", "message"} {
		t, err := template.New(page).Funcs(templateFuncs).ParseFS(templateFiles, "templates/layout.html", "templates/"+page+".html")
		if err != nil {
			return nil, err
		}
		s.pages[page] = t
	}

	app := fiber.New(fiber.Config{
		AppName:               "go-fiber-url-shortener",
		DisableStartupMessage: true,
		CaseSensitive:         true,
		BodyLimit:             16 * 1024,
		ReadTimeout:           10 * time.Second,
		WriteTimeout:          10 * time.Second,
		IdleTimeout:           60 * time.Second,
		ProxyHeader:           d.Config.ProxyHeader,
		EnableIPValidation:    true,
		ErrorHandler:          s.handleError,
	})

	app.Use(s.requestLogger, s.recoverer, s.securityHeaders)

	static, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, err
	}
	app.Use("/static", filesystem.New(filesystem.Config{Root: http.FS(static), MaxAge: 7 * 24 * 3600}))

	writeLimit := limiter.New(limiter.Config{
		Max:        d.Config.RateLimitPerMinute,
		Expiration: time.Minute,
		KeyGenerator: func(c *fiber.Ctx) string {
			return clientIP(c, d.Config.ProxyHeader)
		},
		LimitReached: func(c *fiber.Ctx) error {
			return fiber.NewError(fiber.StatusTooManyRequests, "Too many requests. Please wait a minute and try again.")
		},
	})

	app.Get("/health", s.health)
	app.Get("/", s.home)
	app.Post("/links", writeLimit, s.createForm)
	app.Get("/links/:code", s.statsPage)
	app.Post("/links/:code/manage", writeLimit, s.manageForm)
	app.Get("/links/:code/qr.png", s.qrCode)

	api := app.Group("/api")
	api.Post("/links", writeLimit, s.apiCreate)
	api.Get("/links/:code", s.apiStats)
	api.Patch("/links/:code", writeLimit, s.apiUpdate)
	api.Delete("/links/:code", writeLimit, s.apiDelete)
	api.Use(func(c *fiber.Ctx) error { return fiber.ErrNotFound })

	app.Get("/:code", s.redirect)
	app.Use(func(c *fiber.Ctx) error { return fiber.ErrNotFound })
	return app, nil
}

// pageData is the common view model; Page holds the page-specific data.
type pageData struct {
	Title   string
	Brand   brandView
	Nonce   string
	Version string
	Page    any
}

func (s *server) render(c *fiber.Ctx, status int, page, title string, data any) error {
	var buf bytes.Buffer
	nonce, _ := c.Locals(localNonce).(string)
	err := s.pages[page].ExecuteTemplate(&buf, "layout", pageData{
		Title: title, Brand: s.brand, Nonce: nonce, Version: AssetVersion, Page: data,
	})
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, fiber.MIMETextHTMLCharsetUTF8)
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.Status(status).Send(buf.Bytes())
}

type messageView struct {
	Status  int
	Heading string
	Text    string
}

func (s *server) handleError(c *fiber.Ctx, err error) error {
	code := fiber.StatusInternalServerError
	msg := "Something went wrong on our side. Please try again."
	var fe *fiber.Error
	if errors.As(err, &fe) {
		code = fe.Code
		msg = fe.Message
		if code == fiber.StatusNotFound && (msg == "Not Found" || strings.HasPrefix(msg, "Cannot ")) {
			msg = "There is nothing at this address."
		}
	}
	if code >= 500 {
		s.Log.Error("request failed", "method", c.Method(), "path", c.Path(), "status", code, "error", err.Error())
	}
	if wantsJSON(c) {
		return c.Status(code).JSON(fiber.Map{"error": msg})
	}
	heading := http.StatusText(code)
	if code == fiber.StatusNotFound {
		heading = "Link not found"
	}
	return s.render(c, code, "message", heading, messageView{Status: code, Heading: heading, Text: msg})
}

func wantsJSON(c *fiber.Ctx) bool {
	return strings.HasPrefix(c.Path(), "/api/") || c.Path() == "/health" ||
		(strings.Contains(c.Get(fiber.HeaderAccept), "application/json") && !strings.Contains(c.Get(fiber.HeaderAccept), "text/html"))
}
