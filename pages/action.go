package pages

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/CarlSinclair/csuit-libs/logger"
)

type ActionResult struct {
	Handled bool
	Success bool
	Key     string
	Changed bool
	Action  string
	PageID  int
}

// typedSlug is a slug as people write it: with or without the slash before it.
func typedSlug(raw string) string {
	return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(raw), "/"))
}

func NewVariantInput(get func(string) string) (VariantInput, bool) {
	lang, _ := NormalizeLang(get("new_lang"))
	if lang == "" {
		return VariantInput{}, false
	}
	return VariantInput{
		Lang:    lang,
		Slug:    typedSlug(get("new_slug")),
		Title:   strings.TrimSpace(get("new_title")),
		Body:    get("new_body"),
		Enabled: true,
	}, true
}

func ErrKey(err error) string {
	return errKey(FlashSlug(err))
}

func errKey(slug string) string {
	switch slug {
	case "slug_taken":
		return "legal_err_slug_taken"
	case "bad_slug":
		return "legal_err_bad_slug"
	case "same_as":
		return "legal_err_same_as"
	}
	return "legal_err_generic"
}

func ApplyAction(store Store, get func(string) string, actor string) ActionResult {
	fail := func(key string) ActionResult { return ActionResult{Handled: true, Key: key} }
	ok := func(action string, pageID int, key string) ActionResult {
		return ActionResult{Handled: true, Success: true, Key: key, Changed: true, Action: action, PageID: pageID}
	}
	switch strings.TrimSpace(get("lp_action")) {
	case "add":
		v, valid := NewVariantInput(get)
		if !valid {
			logger.Warn("legal add: empty language %q actor=%s", get("new_lang"), actor)
			return fail("legal_err_generic")
		}
		if get("same_as_on") != "1" {
			id, err := store.AddPage([]VariantInput{v}, actor)
			if err != nil {
				logger.Error("legal add failed lang=%s actor=%s err=%v", v.Lang, actor, err)
				return fail(ErrKey(err))
			}
			return ok("legal_page_added", id, "legal_msg_added")
		}
		id, convErr := strconv.Atoi(get("same_as"))
		if convErr != nil || id <= 0 {
			logger.Warn("legal same-as: invalid same_as=%q lang=%s actor=%s err=%v", get("same_as"), v.Lang, actor, convErr)
			return fail("legal_err_same_as")
		}
		pages, err := store.ListPages()
		if err != nil {
			logger.Error("legal same-as: list failed same_as=%d lang=%s actor=%s err=%v", id, v.Lang, actor, err)
			return fail("legal_err_generic")
		}
		var page *Page
		for i := range pages {
			if pages[i].ID == id {
				page = &pages[i]
			}
		}
		if page == nil {
			logger.Warn("legal same-as: page not found same_as=%d lang=%s actor=%s", id, v.Lang, actor)
			return fail("legal_err_same_as")
		}
		for _, pv := range page.Variants {
			if pv.Exists && SameLang(pv.Lang, v.Lang) {
				logger.Warn("legal same-as: page_id=%d already has lang=%s actor=%s", id, v.Lang, actor)
				return fail("legal_err_same_as")
			}
		}
		if err := store.SavePage(id, page.Enabled, page.ShowUpdated, []VariantInput{v}, actor); err != nil {
			logger.Error("legal same-as failed page_id=%d lang=%s actor=%s err=%v", id, v.Lang, actor, err)
			return fail(ErrKey(err))
		}
		return ok("legal_page_linked", id, "legal_msg_linked")
	case "save":
		existing, err := store.ListPages()
		if err != nil {
			logger.Error("legal save: list failed actor=%s err=%v", actor, err)
			return fail("legal_err_generic")
		}
		langsByPage := map[int][]string{}
		for _, pg := range existing {
			langsByPage[pg.ID] = pg.Langs()
		}
		ids := ParseIDs(get("page_ids"))
		for _, id := range ids {
			pe := get(fmt.Sprintf("page_enabled_%d", id)) == "1"
			if err := store.SavePage(id, pe, true, FormVariantsFor(id, langsByPage[id], get), actor); err != nil {
				logger.Error("legal save failed page_id=%d actor=%s err=%v", id, actor, err)
				return fail(ErrKey(err))
			}
		}
		first := 0
		if len(ids) > 0 {
			first = ids[0]
		}
		return ok("legal_page_saved", first, "legal_msg_saved")
	case "delete":
		id, convErr := strconv.Atoi(get("page_id"))
		if convErr != nil {
			logger.Warn("legal delete: invalid page_id=%q actor=%s err=%v", get("page_id"), actor, convErr)
			return fail("legal_err_generic")
		}
		if err := store.DeletePage(id); err != nil {
			logger.Error("legal delete failed page_id=%d actor=%s err=%v", id, actor, err)
			return fail("legal_err_generic")
		}
		return ok("legal_page_deleted", id, "legal_msg_deleted")
	}
	return ActionResult{}
}
