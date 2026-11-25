package web

import (
	"errors"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/shortener"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
)

type apiError struct {
	Error string `json:"error"`
	Field string `json:"field,omitempty"`
}

func jsonError(c *fiber.Ctx, status int, msg, field string) error {
	return c.Status(status).JSON(apiError{Error: msg, Field: field})
}

type createRequest struct {
	URL   string `json:"url"`
	Alias string `json:"alias"`
}

type linkResponse struct {
	Code      string    `json:"code"`
	ShortURL  string    `json:"shortUrl"`
	TargetURL string    `json:"targetUrl"`
	Disabled  bool      `json:"disabled"`
	CreatedAt time.Time `json:"createdAt"`
	StatsURL  string    `json:"statsUrl"`
	QRURL     string    `json:"qrUrl"`
	EditToken string    `json:"editToken,omitempty"`
}

func (s *server) linkJSON(c *fiber.Ctx, l store.Link) linkResponse {
	o := s.origin(c)
	return linkResponse{Code: l.Code, ShortURL: o + "/" + l.Code, TargetURL: l.TargetURL, Disabled: l.Disabled,
		CreatedAt: l.CreatedAt.UTC(), StatsURL: o + "/links/" + l.Code, QRURL: o + "/links/" + l.Code + "/qr.png"}
}

func (s *server) apiCreate(c *fiber.Ctx) error {
	if !strings.HasPrefix(c.Get(fiber.HeaderContentType), fiber.MIMEApplicationJSON) {
		return jsonError(c, fiber.StatusUnsupportedMediaType, "Send a JSON body with Content-Type: application/json.", "")
	}
	var req createRequest
	if err := c.BodyParser(&req); err != nil {
		return jsonError(c, fiber.StatusBadRequest, "The request body is not valid JSON.", "")
	}
	link, token, err := s.createLink(c, req.URL, req.Alias)
	var ve *shortener.ValidationError
	switch {
	case errors.Is(err, errAliasTaken):
		return jsonError(c, fiber.StatusConflict, errAliasTaken.Message, "alias")
	case errors.As(err, &ve):
		return jsonError(c, fiber.StatusUnprocessableEntity, ve.Message, ve.Field)
	case err != nil:
		return err
	}
	s.Log.Info("link created", "code", link.Code)
	resp := s.linkJSON(c, link)
	resp.EditToken = token
	return c.Status(fiber.StatusCreated).JSON(resp)
}

type countJSON struct {
	Key   string `json:"key"`
	Count int64  `json:"count"`
}

type dayJSON struct {
	Date  string `json:"date"`
	Count int64  `json:"count"`
}

type statsResponse struct {
	linkResponse
	TotalClicks int64       `json:"totalClicks"`
	Daily       []dayJSON   `json:"daily"`
	Referrers   []countJSON `json:"topReferrers"`
	Browsers    []countJSON `json:"browsers"`
	Countries   []countJSON `json:"countries"`
}

func counts(in []store.Count) []countJSON {
	out := make([]countJSON, 0, len(in))
	for _, c := range in {
		out = append(out, countJSON{Key: c.Key, Count: c.Count})
	}
	return out
}

func (s *server) apiStats(c *fiber.Ctx) error {
	link, err := s.loadLink(c)
	if errors.Is(err, fiber.ErrNotFound) {
		return jsonError(c, fiber.StatusNotFound, "Link not found.", "")
	}
	if err != nil {
		return err
	}
	st, err := s.Store.LinkStats(c.UserContext(), link.ID, s.Now())
	if err != nil {
		return err
	}
	resp := statsResponse{linkResponse: s.linkJSON(c, link), TotalClicks: st.Total,
		Referrers: counts(st.Referrers), Browsers: counts(st.Browsers), Countries: counts(st.Countries)}
	for _, d := range st.Daily {
		resp.Daily = append(resp.Daily, dayJSON{Date: d.Day.Format("2006-01-02"), Count: d.Count})
	}
	c.Set(fiber.HeaderCacheControl, "no-store")
	return c.JSON(resp)
}

// authorise loads the link and checks the X-Edit-Token header. When ok is false the error
// response has already been written and err is what the handler must return.
func (s *server) authorise(c *fiber.Ctx) (link store.Link, ok bool, err error) {
	link, err = s.loadLink(c)
	if errors.Is(err, fiber.ErrNotFound) {
		return link, false, jsonError(c, fiber.StatusNotFound, "Link not found.", "")
	}
	if err != nil {
		return link, false, err
	}
	token := strings.TrimSpace(c.Get("X-Edit-Token"))
	if token == "" {
		return link, false, jsonError(c, fiber.StatusUnauthorized, "Send the link's edit token in the X-Edit-Token header.", "")
	}
	if !shortener.TokenMatches(token, link.EditTokenHash) {
		return link, false, jsonError(c, fiber.StatusForbidden, "The edit token does not match this link.", "")
	}
	return link, true, nil
}

type updateRequest struct {
	Disabled *bool `json:"disabled"`
}

func (s *server) apiUpdate(c *fiber.Ctx) error {
	link, ok, err := s.authorise(c)
	if !ok {
		return err
	}
	var req updateRequest
	if err := c.BodyParser(&req); err != nil || req.Disabled == nil {
		return jsonError(c, fiber.StatusUnprocessableEntity, `Send {"disabled": true} or {"disabled": false}.`, "disabled")
	}
	if err := s.Store.SetDisabled(c.UserContext(), link.ID, *req.Disabled); err != nil {
		return err
	}
	link.Disabled = *req.Disabled
	s.Log.Info("link updated", "code", link.Code, "disabled", link.Disabled)
	return c.JSON(s.linkJSON(c, link))
}

func (s *server) apiDelete(c *fiber.Ctx) error {
	link, ok, err := s.authorise(c)
	if !ok {
		return err
	}
	if err := s.Store.DeleteLink(c.UserContext(), link.ID); err != nil {
		return err
	}
	s.Log.Info("link deleted", "code", link.Code)
	return c.SendStatus(fiber.StatusNoContent)
}
