package legalpages

import (
	"fmt"
	"log"
	"strconv"
	"strings"
)

type ActionResult struct {
	Handled bool
	Success bool
	Key     string
	Changed bool
}

func NewVariantInput(get func(string) string) (VariantInput, bool) {
	lang, _ := NormalizeLang(get("new_lang"))
	if lang == "" {
		return VariantInput{}, false
	}
	return VariantInput{
		Lang:    lang,
		Slug:    strings.ToLower(strings.TrimSpace(get("new_slug"))),
		Title:   strings.TrimSpace(get("new_title")),
		Body:    get("new_body"),
		Enabled: true,
	}, true
}

func ErrKey(err error) string {
	switch FlashSlug(err) {
	case "slug_taken":
		return "legal_err_slug_taken"
	case "bad_slug":
		return "legal_err_bad_slug"
	}
	return "legal_err_generic"
}

func ApplyAction(store Store, get func(string) string, actor string) ActionResult {
	fail := func(key string) ActionResult { return ActionResult{Handled: true, Key: key} }
	ok := func(key string) ActionResult {
		return ActionResult{Handled: true, Success: true, Key: key, Changed: true}
	}
	switch strings.TrimSpace(get("lp_action")) {
	case "add":
		v, valid := NewVariantInput(get)
		if !valid {
			log.Printf("legal add: empty language %q actor=%s", get("new_lang"), actor)
			return fail("legal_err_generic")
		}
		if get("same_as_on") != "1" {
			if _, err := store.AddPage([]VariantInput{v}, actor); err != nil {
				log.Printf("legal add failed lang=%s actor=%s err=%v", v.Lang, actor, err)
				return fail(ErrKey(err))
			}
			return ok("legal_msg_added")
		}
		id, convErr := strconv.Atoi(get("same_as"))
		if convErr != nil || id <= 0 {
			log.Printf("legal same-as: invalid same_as=%q lang=%s actor=%s err=%v", get("same_as"), v.Lang, actor, convErr)
			return fail("legal_err_same_as")
		}
		pages, err := store.ListPages()
		if err != nil {
			log.Printf("legal same-as: list failed same_as=%d lang=%s actor=%s err=%v", id, v.Lang, actor, err)
			return fail("legal_err_generic")
		}
		var page *Page
		for i := range pages {
			if pages[i].ID == id {
				page = &pages[i]
			}
		}
		if page == nil {
			log.Printf("legal same-as: page not found same_as=%d lang=%s actor=%s", id, v.Lang, actor)
			return fail("legal_err_same_as")
		}
		for _, pv := range page.Variants {
			if pv.Exists && SameLang(pv.Lang, v.Lang) {
				log.Printf("legal same-as: page_id=%d already has lang=%s actor=%s", id, v.Lang, actor)
				return fail("legal_err_same_as")
			}
		}
		if err := store.SavePage(id, page.Enabled, page.ShowUpdated, []VariantInput{v}, actor); err != nil {
			log.Printf("legal same-as failed page_id=%d lang=%s actor=%s err=%v", id, v.Lang, actor, err)
			return fail(ErrKey(err))
		}
		return ok("legal_msg_linked")
	case "save":
		existing, err := store.ListPages()
		if err != nil {
			log.Printf("legal save: list failed actor=%s err=%v", actor, err)
			return fail("legal_err_generic")
		}
		langsByPage := map[int][]string{}
		for _, pg := range existing {
			langsByPage[pg.ID] = pg.Langs()
		}
		for _, id := range ParseIDs(get("page_ids")) {
			pe := get(fmt.Sprintf("page_enabled_%d", id)) == "1"
			if err := store.SavePage(id, pe, true, FormVariantsFor(id, langsByPage[id], get), actor); err != nil {
				log.Printf("legal save failed page_id=%d actor=%s err=%v", id, actor, err)
				return fail(ErrKey(err))
			}
		}
		return ok("legal_msg_saved")
	case "delete":
		id, convErr := strconv.Atoi(get("page_id"))
		if convErr != nil {
			log.Printf("legal delete: invalid page_id=%q actor=%s err=%v", get("page_id"), actor, convErr)
			return fail("legal_err_generic")
		}
		if err := store.DeletePage(id); err != nil {
			log.Printf("legal delete failed page_id=%d actor=%s err=%v", id, actor, err)
			return fail("legal_err_generic")
		}
		return ok("legal_msg_deleted")
	}
	return ActionResult{}
}
