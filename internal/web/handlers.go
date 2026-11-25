package web

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	qrcode "github.com/skip2/go-qrcode"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/shortener"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

const maxCodeAttempts = 5

// origin is the public origin used in short links: BASE_URL, else derived from the request.
func (s *server) origin(c *fiber.Ctx) string {
	if s.Config.BaseURL != "" {
		return s.Config.BaseURL
	}
	return c.Protocol() + "://" + strings.ToLower(c.Hostname())
}

func (s *server) shortURL(c *fiber.Ctx, code string) string { return s.origin(c) + "/" + code }

// blockedHosts are the shortener's own hosts, which may not be link targets.
func (s *server) blockedHosts(c *fiber.Ctx) []string {
	hosts := []string{c.Hostname()}
	if s.Config.BaseURL != "" {
		hosts = append(hosts, strings.SplitN(s.Config.BaseURL, "://", 2)[1])
	}
	return hosts
}

// createLink validates input and stores a new link, returning it with its one-time edit token.
func (s *server) createLink(c *fiber.Ctx, rawURL, rawAlias string) (store.Link, string, error) {
	target, err := shortener.ValidateTargetURL(rawURL, s.blockedHosts(c)...)
	if err != nil {
		return store.Link{}, "", err
	}
	alias, err := shortener.ValidateAlias(rawAlias)
	if err != nil {
		return store.Link{}, "", err
	}
	token, hash, err := shortener.NewEditToken()
	if err != nil {
		return store.Link{}, "", err
	}
	ctx := c.UserContext()
	if alias != "" {
		link, err := s.Store.CreateLink(ctx, alias, target, hash)
		if errors.Is(err, store.ErrCodeTaken) {
			return store.Link{}, "", errAliasTaken
		}
		return link, token, err
	}
	for i := 0; i < maxCodeAttempts; i++ {
		code, err := shortener.NewCode()
		if err != nil {
			return store.Link{}, "", err
		}
		if _, err := shortener.ValidateAlias(code); err != nil {
			continue // a generated code that happens to be a reserved word
		}
		link, err := s.Store.CreateLink(ctx, code, target, hash)
		if errors.Is(err, store.ErrCodeTaken) {
			continue
		}
		return link, token, err
	}
	return store.Link{}, "", errors.New("could not allocate a unique code")
}

var errAliasTaken = &shortener.ValidationError{Field: "alias", Message: "This alias is already taken. Choose another one."}

// ---------- health ----------

func (s *server) health(c *fiber.Ctx) error {
	c.Set(fiber.HeaderCacheControl, "no-store")
	ctx, cancel := context.WithTimeout(c.UserContext(), 2*time.Second)
	defer cancel()
	if err := s.Store.Ping(ctx); err != nil {
		s.Log.Warn("health check failed", "check", "db", "error", err.Error())
		return c.Status(fiber.StatusServiceUnavailable).JSON(fiber.Map{"status": "error", "checks": fiber.Map{"db": "error"}})
	}
	return c.JSON(fiber.Map{"status": "ok", "checks": fiber.Map{"db": "ok"}})
}

// ---------- HTML pages ----------

type homeView struct {
	URL, Alias string
	Errors     map[string]string
	Links      int64
	Clicks     int64
	DemoCode   string
}

func (s *server) homeData(c *fiber.Ctx, v homeView) (homeView, error) {
	var err error
	v.Links, v.Clicks, err = s.Store.Totals(c.UserContext())
	if err != nil {
		return v, err
	}
	if _, err := s.Store.GetLink(c.UserContext(), store.DemoCode); err == nil {
		v.DemoCode = store.DemoCode
	}
	return v, nil
}

func (s *server) home(c *fiber.Ctx) error {
	v, err := s.homeData(c, homeView{})
	if err != nil {
		return err
	}
	return s.render(c, fiber.StatusOK, "home", "Shorten a link", v)
}

type createdView struct {
	Code, ShortURL, TargetURL, EditToken string
}

func (s *server) createForm(c *fiber.Ctx) error {
	rawURL, rawAlias := c.FormValue("url"), c.FormValue("alias")
	link, token, err := s.createLink(c, rawURL, rawAlias)
	var ve *shortener.ValidationError
	if errors.As(err, &ve) {
		v, herr := s.homeData(c, homeView{URL: rawURL, Alias: rawAlias, Errors: map[string]string{ve.Field: ve.Message}})
		if herr != nil {
			return herr
		}
		return s.render(c, fiber.StatusUnprocessableEntity, "home", "Shorten a link", v)
	}
	if err != nil {
		return err
	}
	s.Log.Info("link created", "code", link.Code)
	return s.render(c, fiber.StatusCreated, "created", "Your short link", createdView{
		Code: link.Code, ShortURL: s.shortURL(c, link.Code), TargetURL: link.TargetURL, EditToken: token,
	})
}

type statsView struct {
	Link     store.Link
	ShortURL string
	Stats    store.Stats
	Chart    shortener.Chart
	Notice   string
	Error    string
}

func (s *server) loadLink(c *fiber.Ctx) (store.Link, error) {
	code := c.Params("code")
	if !shortener.IsValidCode(code) {
		return store.Link{}, fiber.ErrNotFound
	}
	link, err := s.Store.GetLink(c.UserContext(), code)
	if errors.Is(err, store.ErrNotFound) {
		return link, fiber.ErrNotFound
	}
	return link, err
}

func (s *server) statsView(c *fiber.Ctx, link store.Link) (statsView, error) {
	st, err := s.Store.LinkStats(c.UserContext(), link.ID, s.Now())
	if err != nil {
		return statsView{}, err
	}
	return statsView{Link: link, ShortURL: s.shortURL(c, link.Code), Stats: st,
		Chart: shortener.BuildChart(st.Daily, 560, 180)}, nil
}

var notices = map[string]string{
	"disabled": "The link is disabled. Visitors now see “link disabled” instead of being redirected.",
	"enabled":  "The link is enabled again and redirects visitors.",
}

func (s *server) statsPage(c *fiber.Ctx) error {
	link, err := s.loadLink(c)
	if err != nil {
		return err
	}
	v, err := s.statsView(c, link)
	if err != nil {
		return err
	}
	v.Notice = notices[c.Query("updated")]
	return s.render(c, fiber.StatusOK, "stats", "Stats for /"+link.Code, v)
}

func (s *server) manageForm(c *fiber.Ctx) error {
	link, err := s.loadLink(c)
	if err != nil {
		return err
	}
	action := c.FormValue("action")
	if action != "disable" && action != "enable" && action != "delete" {
		return fiber.NewError(fiber.StatusBadRequest, "Unknown action.")
	}
	if !shortener.TokenMatches(strings.TrimSpace(c.FormValue("token")), link.EditTokenHash) {
		v, err := s.statsView(c, link)
		if err != nil {
			return err
		}
		v.Error = "That edit token does not match this link."
		return s.render(c, fiber.StatusForbidden, "stats", "Stats for /"+link.Code, v)
	}
	switch action {
	case "delete":
		if err := s.Store.DeleteLink(c.UserContext(), link.ID); err != nil {
			return err
		}
		s.Log.Info("link deleted", "code", link.Code)
		return s.render(c, fiber.StatusOK, "message", "Link deleted", messageView{
			Status: 200, Heading: "Link deleted", Text: "/" + link.Code + " and its click history were deleted. The short URL no longer works.",
		})
	default:
		disabled := action == "disable"
		if err := s.Store.SetDisabled(c.UserContext(), link.ID, disabled); err != nil {
			return err
		}
		s.Log.Info("link updated", "code", link.Code, "disabled", disabled)
		return c.Redirect("/links/"+link.Code+"?updated="+action+"d", fiber.StatusSeeOther)
	}
}

func (s *server) qrCode(c *fiber.Ctx) error {
	link, err := s.loadLink(c)
	if err != nil {
		return err
	}
	png, err := qrcode.Encode(s.shortURL(c, link.Code), qrcode.Medium, 320)
	if err != nil {
		return err
	}
	c.Set(fiber.HeaderContentType, "image/png")
	c.Set(fiber.HeaderCacheControl, "public, max-age=3600")
	return c.Send(png)
}

// redirect answers /:code with a 302 and queues the click.
func (s *server) redirect(c *fiber.Ctx) error {
	link, err := s.loadLink(c)
	if err != nil {
		return err
	}
	if link.Disabled {
		return s.render(c, fiber.StatusGone, "message", "Link disabled", messageView{
			Status: 410, Heading: "Link disabled", Text: "The owner of this short link has disabled it.",
		})
	}
	if c.Method() == fiber.MethodGet {
		s.Clicks.Record(store.Click{
			LinkID:       link.ID,
			At:           s.Now().UTC(),
			ReferrerHost: shortener.ReferrerHost(c.Get(fiber.HeaderReferer)),
			UAFamily:     shortener.UAFamily(c.Get(fiber.HeaderUserAgent)),
			Country:      shortener.Country(c.Get("Cf-Ipcountry")),
		})
	}
	c.Set(fiber.HeaderCacheControl, "private, no-store")
	return c.Redirect(link.TargetURL, fiber.StatusFound)
}
