package helpkit

const SectionsTemplate = `{{define "helpkit_faq"}}
<div class="card" id="staff-faq">
<div class="page-tools"><h2>{{t .Lang "support_faq_staff_title"}}</h2>
{{if .Admin}}<a href="#faq-new" class="btn btn-primary btn-icon-only" title="{{t .Lang "faq_add"}}" aria-label="{{t .Lang "faq_add"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-plus"></use></svg></a>{{end}}</div>
{{if .StaffErr}}<div class="alert alert-error">{{.StaffErr}}</div>{{end}}
{{if .StaffFAQ}}<input type="search" class="mt-15" autocomplete="off" placeholder="{{t .Lang "faq_search_placeholder"}}" aria-label="{{t .Lang "faq_search_placeholder"}}" data-faq-search-url="{{.StaffSearchURL}}" data-faq-results="staff-results" data-faq-all="staff-all" data-faq-item-class="faq-item" data-faq-answer-class="" data-faq-note-class="opacity-70" data-faq-empty="{{t .Lang "faq_search_empty"}}" data-faq-error="{{t .Lang "faq_search_error"}}"><div id="staff-results" hidden></div>
<div id="staff-all">{{end}}
{{range .StaffFAQ}}<details class="faq-item"><summary><strong>{{.Question}}</strong>{{if not .Enabled}} <span class="badge">{{t $.Lang "faq_disabled"}}</span>{{end}}</summary><p>{{.Answer}}</p>
{{if $.Admin}}<div class="row-actions"><a href="#faq-{{.ID}}" class="btn btn-secondary btn-icon-only" title="{{t $.Lang "edit"}}" aria-label="{{t $.Lang "edit"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-pen"></use></svg></a>
<a href="#faq-del-{{.ID}}" class="btn btn-secondary btn-icon-only" title="{{t $.Lang "delete"}}" aria-label="{{t $.Lang "delete"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-trash"></use></svg></a></div>{{end}}</details>
{{else}}{{if not .StaffErr}}<p class="opacity-70">{{t $.Lang "support_faq_staff_none"}}</p>{{end}}{{end}}
{{if .StaffFAQ}}</div>{{end}}
</div>
<div class="card" id="platform-faq">
<h2>{{t .Lang "support_faq_platform_title"}}</h2>
{{if .PlatformErr}}<div class="alert alert-error">{{.PlatformErr}}</div>{{end}}
{{if .Platform}}<input type="search" class="mt-15" autocomplete="off" placeholder="{{t .Lang "faq_search_placeholder"}}" aria-label="{{t .Lang "faq_search_placeholder"}}" data-faq-search-url="{{.PlatformSearchURL}}" data-faq-results="platform-results" data-faq-all="platform-all" data-faq-item-class="faq-item" data-faq-answer-class="" data-faq-note-class="opacity-70" data-faq-empty="{{t .Lang "faq_search_empty"}}" data-faq-error="{{t .Lang "faq_search_error"}}"><div id="platform-results" hidden></div>
<div id="platform-all">{{end}}
{{range .Platform}}<details class="faq-item"><summary><strong>{{.Question}}</strong></summary><p>{{.Answer}}</p></details>
{{else}}{{if not .PlatformErr}}<p class="opacity-70">{{t $.Lang "support_faq_platform_none"}}</p>{{end}}{{end}}
{{if .Platform}}</div>{{end}}
</div>
{{if .Admin}}
<div id="faq-new" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t .Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t .Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t .Lang "faq_add"}}</h2></div>
<form method="post" action="{{.FAQBase}}/add">{{template "csrf" .}}
<div class="field"><label for="fq-q">{{t .Lang "faq_question"}}</label><input id="fq-q" name="question" type="text" maxlength="300" required></div>
<div class="field"><label for="fq-a">{{t .Lang "faq_answer"}}</label><textarea id="fq-a" name="answer" rows="6" maxlength="4000" required></textarea></div>
<div class="field"><label for="fq-p">{{t .Lang "rule_position"}}</label><input id="fq-p" name="position" type="number" value="0"></div>
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t .Lang "cancel"}}" title="{{t .Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn-icon-only btn btn-primary" aria-label="{{t .Lang "save"}}" title="{{t .Lang "save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div>
</form></div></div>
{{range .StaffFAQ}}
<div id="faq-{{.ID}}" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t $.Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t $.Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t $.Lang "edit"}}</h2></div>
<form method="post" action="{{$.FAQBase}}/edit">{{template "csrf" $}}<input type="hidden" name="id" value="{{.ID}}">
<div class="field"><label for="fq-q-{{.ID}}">{{t $.Lang "faq_question"}}</label><input id="fq-q-{{.ID}}" name="question" type="text" maxlength="300" required value="{{.Question}}"></div>
<div class="field"><label for="fq-a-{{.ID}}">{{t $.Lang "faq_answer"}}</label><textarea id="fq-a-{{.ID}}" name="answer" rows="6" maxlength="4000" required>{{.Answer}}</textarea></div>
<div class="field"><label for="fq-p-{{.ID}}">{{t $.Lang "rule_position"}}</label><input id="fq-p-{{.ID}}" name="position" type="number" value="{{.Position}}"></div>
<div class="tswitch-row"><span class="tswitch-text">{{t $.Lang "enabled"}}</span><div class="tswitch"><input type="checkbox" class="tswitch-input" id="fq-e-{{.ID}}" name="enabled" value="1"{{if .Enabled}} checked{{end}}><label for="fq-e-{{.ID}}" class="tswitch-label"><div class="ball"></div></label></div></div>
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t $.Lang "cancel"}}" title="{{t $.Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn-icon-only btn btn-primary" aria-label="{{t $.Lang "save"}}" title="{{t $.Lang "save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div>
</form></div></div>
<div id="faq-del-{{.ID}}" class="modal"><a href="#" class="modal-close-overlay" aria-label="{{t $.Lang "close"}}"></a><div class="modal-content"><a href="#" class="close-x" aria-label="{{t $.Lang "close"}}">&times;</a>
<div class="modal-header"><h2>{{t $.Lang "confirm_title"}}</h2></div>
<form method="post" action="{{$.FAQBase}}/delete">{{template "csrf" $}}<input type="hidden" name="id" value="{{.ID}}"><p>{{.Question}}</p>
<div class="modal-footer"><a href="#" class="btn-icon-only btn btn-secondary" aria-label="{{t $.Lang "cancel"}}" title="{{t $.Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn-icon-only btn btn-danger" aria-label="{{t $.Lang "delete"}}" title="{{t $.Lang "delete"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div>
</form></div></div>
{{end}}{{end}}
{{end}}
{{define "helpkit_channels"}}<div class="contact-options">
<a href="mailto:{{.Channels.Email}}" class="btn"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-envelope"></use></svg> {{t .Lang "contact_email_btn"}}</a>
{{if .Channels.TelegramURL}}<a href="{{.Channels.TelegramURL}}" class="btn"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-telegram"></use></svg> {{t .Lang "contact_telegram_btn"}}</a>{{end}}
</div>{{end}}
{{define "helpkit_contact"}}<div class="card contact-card">
<div class="contact-head"><h1><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-headset"></use></svg> {{t .Lang "contact_title"}}</h1><p class="opacity-70">{{t .Lang "contact_intro"}}</p></div>
{{template "helpkit_channels" .}}
<hr class="contact-divider">
<h4 class="text-center mb-15">{{t .Lang "contact_form_title"}}</h4>
<form action="/contact" method="post" class="contact-form">{{template "csrf" .}}
<div class="field"><label for="contact_name">{{t .Lang "contact_name"}}</label><input type="text" id="contact_name" name="name" maxlength="100" required></div>
<div class="field"><label for="contact_handle">{{t .Lang "contact_handle"}}</label><input type="text" id="contact_handle" name="contact" maxlength="200" placeholder="@username"></div>
<div class="field"><label for="contact_email">{{t .Lang "label_email"}}</label><input type="email" id="contact_email" name="email" maxlength="200"></div>
<div class="field"><label for="contact_message">{{t .Lang "contact_message"}}</label><textarea id="contact_message" name="use_case" rows="4" maxlength="3000"></textarea></div>
<div class="field hp-field" aria-hidden="true"><input type="text" name="website" tabindex="-1" autocomplete="off"></div>
<button type="submit" class="btn btn-primary w-100">{{t .Lang "contact_submit"}}</button>
</form></div>
{{template "helpkit_faq_public" .}}{{end}}
{{define "helpkit_faq_public"}}<div class="card" id="platform-faq"><h2>{{t .Lang "support_faq_platform_title"}}</h2>
{{if .PlatformErr}}<div class="alert alert-error">{{.PlatformErr}}</div>{{end}}
{{if .Platform}}<input type="search" class="mt-15" autocomplete="off" placeholder="{{t .Lang "faq_search_placeholder"}}" aria-label="{{t .Lang "faq_search_placeholder"}}" data-faq-search-url="{{.PlatformSearchURL}}" data-faq-results="platform-results" data-faq-all="platform-all" data-faq-item-class="faq-item" data-faq-answer-class="" data-faq-note-class="opacity-70" data-faq-empty="{{t .Lang "faq_search_empty"}}" data-faq-error="{{t .Lang "faq_search_error"}}"><div id="platform-results" hidden></div>
<div id="platform-all">{{range .Platform}}<details class="faq-item"><summary><strong>{{.Question}}</strong></summary><p>{{.Answer}}</p></details>{{end}}</div>
{{else}}{{if not .PlatformErr}}<p class="opacity-70">{{t .Lang "support_faq_platform_none"}}</p>{{end}}{{end}}</div>{{end}}`
