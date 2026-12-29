package faq

const viewTemplates = `{{define "block"}}<div class="card hk-block" id="{{.B.ID}}">
<div class="hk-head"><h2>{{.B.Title}}</h2>{{if .B.ManageURL}}<a href="{{.B.ManageURL}}" class="btn btn-secondary btn-icon-only" title="{{t .Lang "edit"}}" aria-label="{{t .Lang "edit"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-pen"></use></svg></a>{{end}}</div>
{{if .B.Err}}<div class="alert alert-error">{{.B.Err}}</div>{{end}}
{{if and .B.Items .B.SearchURL}}<input type="search" class="hk-search" autocomplete="off" placeholder="{{t .Lang "faq_search_placeholder"}}" aria-label="{{t .Lang "faq_search_placeholder"}}" data-faq-search-url="{{.B.SearchURL}}" data-faq-results="{{.B.ID}}-results" data-faq-all="{{.B.ID}}-all" data-faq-item-class="faq-item" data-faq-answer-class="faq-answer" data-faq-note-class="opacity-70" data-faq-empty="{{t .Lang "faq_search_empty"}}" data-faq-error="{{t .Lang "faq_search_error"}}">
<div id="{{.B.ID}}-results" hidden></div>{{end}}
<div id="{{.B.ID}}-all">{{range .B.Items}}<details class="faq-item"><summary><strong>{{.Question}}</strong></summary><p class="faq-answer">{{.Answer}}</p></details>{{else}}{{if not .B.Err}}<p class="opacity-70">{{.B.Empty}}</p>{{end}}{{end}}</div>
</div>{{end}}
{{define "blocks"}}{{range .Blocks}}{{template "block" (pair $.Lang .)}}{{end}}{{if .Scripts}}<script data-rerun src="/static/shared/faq_search.js" defer></script>{{end}}{{end}}
{{define "help"}}<div class="hk">{{template "blocks" .}}</div>{{end}}
{{define "captcha"}}<div class="captcha-game-container" data-captcha-required="1" data-msg-expired="{{t . "captcha_expired"}}" data-msg-busy="{{t . "captcha_securing"}}" data-msg-secured="{{t . "captcha_secured"}}" data-tooltip-disabled="{{t . "captcha_submit_disabled"}}" aria-live="polite">
<div class="captcha-game-view"><div class="captcha-game-card">
<div class="captcha-instructions"><p>{{t . "captcha_instr_text"}}</p><button type="button" class="btn btn-secondary refresh-captcha-btn" title="{{t . "captcha_refresh_aria"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-sync"></use></svg><span>{{t . "captcha_refresh_label"}}</span></button></div>
<div class="captcha-game-controls"><div class="captcha-image-wrapper"><img class="captcha-image-main" alt="{{t . "captcha_alt"}}"></div>
<div class="captcha-slider-container"><input type="range" min="0" max="360" value="0" class="captcha-slider"></div>
<input type="hidden" name="captcha_id" value=""><input type="hidden" name="captcha_answer" value=""></div>
</div></div>
<div class="captcha-success-view" aria-hidden="true"><div class="icon"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check-circle"></use></svg></div><p>{{t . "captcha_verified"}}</p></div>
</div>{{end}}
{{define "channels"}}<div class="contact-options">
{{if .Contact.Email}}<a href="mailto:{{.Contact.Email}}" class="btn btn-primary"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-envelope"></use></svg> {{t .Lang "contact_email_btn"}}</a>{{end}}
{{if .Contact.TelegramURL}}<a href="{{.Contact.TelegramURL | link}}" class="btn btn-secondary"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-telegram"></use></svg> {{t .Lang "contact_telegram_btn"}}</a>{{end}}
{{if .Contact.HelpdeskURL}}<a href="{{.Contact.HelpdeskURL}}" class="btn btn-secondary"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-headset"></use></svg> {{t .Lang "contact_helpdesk"}}</a>{{end}}
</div>{{end}}
{{define "channelcard"}}<div class="hk"><div class="card"><h2>{{t .Lang "contact_title"}}</h2>{{template "channels" .}}</div></div>{{end}}
{{define "contact"}}<div class="hk"><div class="card contact-card">
<div class="hk-contact-head"><h1><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-headset"></use></svg> {{t .Lang "contact_title"}}</h1>{{if .Intro}}<p class="opacity-70">{{.Intro}}</p>{{end}}</div>
{{template "channels" .}}
{{if .Contact.Action}}<hr class="hk-divider"><h3 class="hk-form-title">{{t .Lang "contact_form_title"}}</h3>
<form action="{{.Contact.Action}}" method="post" class="hk-form{{if .Contact.FormClass}} {{.Contact.FormClass}}{{end}}"><input type="hidden" name="{{.Contact.CSRFName}}" value="{{.Contact.CSRF}}">
<div class="hk-field"><label for="hk-name">{{t .Lang "contact_name"}}</label><input type="text" id="hk-name" name="name" maxlength="100" value="{{.Contact.Name}}" required></div>
<div class="hk-field"><label for="hk-handle">{{t .Lang "contact_handle"}}</label><input type="text" id="hk-handle" name="contact" maxlength="200" placeholder="@username"></div>
<div class="hk-field"><label for="hk-email">{{t .Lang "label_email"}}</label><input type="email" id="hk-email" name="email" maxlength="200" value="{{.Contact.ReplyTo}}"{{if .Contact.EmailNeeded}} required{{end}}></div>
<div class="hk-field"><label for="hk-message">{{t .Lang "contact_message"}}</label><textarea id="hk-message" name="use_case" rows="4" maxlength="3000"{{if .Contact.NeedMessage}} required{{end}}></textarea></div>
{{if .Contact.Honeypot}}<div class="hk-hp" aria-hidden="true"><input type="text" name="website" tabindex="-1" autocomplete="off"></div>{{end}}
{{if .Contact.Captcha}}{{template "captcha" .Lang}}<button type="submit" class="btn btn-primary hk-submit button-submit" disabled data-tooltip="{{t .Lang "captcha_required"}}">{{t .Lang "contact_submit"}}</button>{{if .Contact.Script}}<script data-rerun src="{{.Contact.Script}}" defer></script>{{end}}
{{else}}<button type="submit" class="btn btn-primary hk-submit">{{t .Lang "contact_submit"}}</button>{{end}}
</form>{{end}}
</div>{{template "blocks" .}}</div>{{end}}
{{define "manage"}}<div class="hk"><div class="card hk-block" id="staff-faq">
<div class="hk-head"><h2>{{.Title}}{{.Hint}}</h2><a href="#faq-new" class="btn btn-primary btn-icon-only" title="{{t .Lang "faq_add"}}" aria-label="{{t .Lang "faq_add"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-plus"></use></svg></a></div>
{{if .Err}}<div class="alert alert-error">{{.Err}}</div>{{end}}
{{range .Items}}<details class="faq-item"><summary><strong>{{.Question}}</strong>{{if $.AnyLang}} <span class="badge badge-neutral">{{label .Lang $.Lang}}</span>{{end}}{{if and $.Audiences .StaffOnly}} <span class="badge badge-neutral">{{t $.Lang "faq_staff_only"}}</span>{{end}}{{if not .Enabled}} <span class="badge badge-neutral">{{t $.Lang "faq_disabled"}}</span>{{end}}</summary><p class="faq-answer">{{.Answer}}</p>
<div class="hk-actions"><a href="#faq-{{.ID}}" class="btn btn-secondary btn-icon-only" title="{{t $.Lang "edit"}}" aria-label="{{t $.Lang "edit"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-pen"></use></svg></a><a href="#faq-del-{{.ID}}" class="btn btn-danger btn-icon-only" title="{{t $.Lang "delete"}}" aria-label="{{t $.Lang "delete"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-trash"></use></svg></a></div></details>
{{else}}{{if not .Err}}<p class="opacity-70">{{t .Lang "support_faq_staff_none"}}</p>{{end}}{{end}}
</div>
<div id="faq-new" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t .Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t .Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t .Lang "faq_add"}}</h2></div>
<form method="post" action="{{.Base}}{{if not .OnePath}}/add{{end}}"><input type="hidden" name="{{.CSRFName}}" value="{{.CSRF}}"><input type="hidden" name="action" value="add">{{if .AnyLang}}<div class="hk-field"><label for="fq-l">{{t .Lang "faq_language"}}</label><input id="fq-l" name="lang" type="text" list="fq-langs" autocomplete="off" required><datalist id="fq-langs">{{range suggest .Lang}}<option value="{{.}}"></option>{{end}}</datalist></div>{{end}}<div class="hk-field"><label for="fq-q">{{t $.Lang "faq_question"}}</label><input id="fq-q" name="question" type="text" maxlength="{{$.MaxQ}}" required></div>
<div class="hk-field"><label for="fq-a">{{t $.Lang "faq_answer"}}</label><textarea id="fq-a" name="answer" rows="6" maxlength="{{$.MaxA}}" required></textarea></div>
<div class="hk-field"><label for="fq-p">{{t $.Lang "rule_position"}}</label><input id="fq-p" name="position" type="number" value="0"></div>
{{if $.Audiences}}<div class="tswitch-row"><span class="tswitch-text">{{t $.Lang "faq_staff_only"}}</span><div class="tswitch"><input type="checkbox" class="tswitch-input" id="fq-s" name="staff_only" value="1"><label for="fq-s" class="tswitch-label"><div class="ball"></div></label></div></div>{{end}}
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t .Lang "cancel"}}" title="{{t .Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn btn-primary btn-icon-only" aria-label="{{t .Lang "save"}}" title="{{t .Lang "save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form>
</div></div>
{{range .Items}}<div id="faq-{{.ID}}" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t $.Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t $.Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t $.Lang "edit"}}</h2></div>
<form method="post" action="{{$.Base}}{{if not $.OnePath}}/edit{{end}}"><input type="hidden" name="{{$.CSRFName}}" value="{{$.CSRF}}"><input type="hidden" name="action" value="save"><input type="hidden" name="id" value="{{.ID}}"><div class="hk-field"><label for="fq-q-{{.ID}}">{{t $.Lang "faq_question"}}</label><input id="fq-q-{{.ID}}" name="question" type="text" maxlength="{{$.MaxQ}}" required value="{{.Question}}"></div>
<div class="hk-field"><label for="fq-a-{{.ID}}">{{t $.Lang "faq_answer"}}</label><textarea id="fq-a-{{.ID}}" name="answer" rows="6" maxlength="{{$.MaxA}}" required>{{.Answer}}</textarea></div>
<div class="hk-field"><label for="fq-p-{{.ID}}">{{t $.Lang "rule_position"}}</label><input id="fq-p-{{.ID}}" name="position" type="number" value="{{.Position}}"></div>
{{if $.Audiences}}<div class="tswitch-row"><span class="tswitch-text">{{t $.Lang "faq_staff_only"}}</span><div class="tswitch"><input type="checkbox" class="tswitch-input" id="fq-s-{{.ID}}" name="staff_only" value="1"{{if .StaffOnly}} checked{{end}}><label for="fq-s-{{.ID}}" class="tswitch-label"><div class="ball"></div></label></div></div>{{end}}
<div class="tswitch-row"><span class="tswitch-text">{{t $.Lang "enabled"}}</span><div class="tswitch"><input type="checkbox" class="tswitch-input" id="fq-e-{{.ID}}" name="enabled" value="1"{{if .Enabled}} checked{{end}}><label for="fq-e-{{.ID}}" class="tswitch-label"><div class="ball"></div></label></div></div>
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t $.Lang "cancel"}}" title="{{t $.Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn btn-primary btn-icon-only" aria-label="{{t $.Lang "save"}}" title="{{t $.Lang "save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div></form>
</div></div>
<div id="faq-del-{{.ID}}" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t $.Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t $.Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t $.Lang "confirm_title"}}</h2></div>
<form method="post" action="{{$.Base}}{{if not $.OnePath}}/delete{{end}}"><input type="hidden" name="{{$.CSRFName}}" value="{{$.CSRF}}"><input type="hidden" name="action" value="delete"><input type="hidden" name="id" value="{{.ID}}"><p>{{.Question}}</p>
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t $.Lang "cancel"}}" title="{{t $.Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn btn-danger btn-icon-only" aria-label="{{t $.Lang "delete"}}" title="{{t $.Lang "delete"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-trash"></use></svg></button></div></form>
</div></div>
{{end}}</div>{{end}}
`
