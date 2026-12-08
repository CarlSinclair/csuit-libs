package uikit

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/tenantself"
)

const referralTemplate = `<div id="modal-referral" class="modal" data-copied="{{.Copied}}"><a href="#" class="modal-close-overlay"></a><div class="modal-content card referral-modal"><a href="#" class="close-x">&times;</a>
<div class="modal-header"><h2>{{.Title}}</h2></div>
<div class="form-group"><label for="referral_code">{{.CodeLabel}}</label><div class="flex gap-10"><input type="text" id="referral_code" value="{{.Code}}" readonly><button type="button" class="btn btn-icon-only btn-secondary" data-copy-from="referral_code" title="{{.Copy}}" aria-label="{{.Copy}}"><svg class="icon" aria-hidden="true"><use href="{{.Icons}}#fa-copy"></use></svg></button></div></div>
<div class="form-group"><label for="referral_link">{{.LinkLabel}}</label><div class="flex gap-10"><input type="text" id="referral_link" value="{{.URL}}" readonly><button type="button" class="btn btn-icon-only btn-secondary" data-copy-from="referral_link" title="{{.Copy}}" aria-label="{{.Copy}}"><svg class="icon" aria-hidden="true"><use href="{{.Icons}}#fa-copy"></use></svg></button></div></div>
{{if .ReferredBy}}<p class="opacity-70 mb-0 mt-10">{{.ReferredByLabel}}: {{.ReferredBy}}</p>{{end}}
</div></div>
<script src="{{.Prefix}}ui-copy.js" defer></script>`

var referralTmpl = template.Must(template.New("uikit-referral").Parse(referralTemplate))

// ReferralModal renders the tenant's own referral code and link as the
// shared referral modal. It returns empty html when this instance has no
// referral code (a root instance, or the controller is unreachable); the
// cause is logged by tenantself.
func ReferralModal(lang string) template.HTML {
	ref, err := tenantself.GetOwnReferralCached()
	if err != nil || ref == nil {
		return ""
	}
	by := ref.ReferredByHost
	if by == "" {
		by = ref.ReferredByCode
	}
	var b bytes.Buffer
	err = referralTmpl.Execute(&b, map[string]string{
		"Title": BillingText(lang, "referral.title"), "CodeLabel": BillingText(lang, "referral.code"), "LinkLabel": BillingText(lang, "referral.link"),
		"Copy": BillingText(lang, "referral.copy"), "Copied": BillingText(lang, "referral.copied"), "ReferredByLabel": BillingText(lang, "referral.referred_by"),
		"Code": ref.Code, "URL": ref.URL, "ReferredBy": by, "Icons": SharedIcons, "Prefix": Prefix,
	})
	if err != nil {
		logger.Error("uikit: referral modal render failed: %v", err)
		return ""
	}
	return template.HTML(b.String())
}

// ReferralNav is the label of the toolbar item that opens the modal.
func ReferralNav(lang string) string { return BillingText(lang, "referral.title") }
