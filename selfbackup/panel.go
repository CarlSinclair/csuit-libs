package selfbackup

import (
	"bytes"
	"context"
	"encoding/json"
	"html/template"
	"net/http"
	"time"

	"github.com/CarlSinclair/csuit-libs/auditlog"
	"github.com/CarlSinclair/csuit-libs/logger"
)

const RepoPlaceholder = "https://github.com/you/backups.git"

type LastRun struct {
	Status     string
	Error      string
	FinishedAt time.Time
}

type PanelOptions struct {
	T                   func(key string) string
	Settings            Settings
	Action              string
	RunAction           string
	CSRFName, CSRFValue string
	Last                *LastRun
}

const panelHTML = `<section class="card sb-card">
<h2>{{t "selfbackup.title" "Backups"}}</h2>

<p class="sb-last"><strong>{{t "selfbackup.last_run" "Last backup"}}:</strong> {{if .O.Last}}{{if eq .O.Last.Status "succeeded"}}<span class="text-success">{{t "selfbackup.status_succeeded" "Succeeded"}}</span>{{else if eq .O.Last.Status "running"}}<span class="opacity-70">{{t "selfbackup.status_running" "Running"}}</span>{{else}}<span class="text-error">{{t "selfbackup.status_failed" "Failed"}}{{if .O.Last.Error}}: {{.O.Last.Error}}{{end}}</span>{{end}}{{else}}<span class="opacity-70">{{t "selfbackup.never" "Never run"}}</span>{{end}}</p>
<form method="post" action="{{.O.Action}}" class="stack sb-form" data-swap data-swap-ok="{{t "selfbackup.saved" "Saved"}}">{{if .O.CSRFName}}<input type="hidden" name="{{.O.CSRFName}}" value="{{.O.CSRFValue}}">{{end}}
<div class="form-group"><label for="sb-mode">{{t "selfbackup.mode" "Backup mode"}}</label>
<select id="sb-mode" name="backup_mode"><option value="hosted"{{if eq .O.Settings.Mode "hosted"}} selected{{end}}>{{t "selfbackup.mode_hosted" "Hosted"}}</option><option value="self_hosted"{{if eq .O.Settings.Mode "self_hosted"}} selected{{end}}>{{t "selfbackup.mode_self" "Self-hosted"}}</option></select>
<p class="opacity-70">{{t "selfbackup.mode_hint" ""}}</p></div>
<div class="sb-self" data-when-name="backup_mode" data-when-value="self_hosted"><div class="form-group"><label for="sb-repo">{{t "selfbackup.repo" "Git repository URL"}}</label>
<input id="sb-repo" type="text" name="backup_git_repo_url" value="{{.O.Settings.RepoURL}}" placeholder="{{t "selfbackup.repo_placeholder" .Placeholder}}" autocomplete="off"></div>
<div class="form-group"><label for="sb-branch">{{t "selfbackup.branch" "Branch"}}</label>
<input id="sb-branch" type="text" name="backup_git_branch" value="{{.Branch}}" autocomplete="off"></div>
<div class="form-group"><label for="sb-token">{{t "selfbackup.token" "Access token"}}</label>
<input id="sb-token" type="password" name="backup_git_token" value="{{.O.Settings.Token}}" autocomplete="new-password">
<p class="opacity-70">{{t "selfbackup.token_hint" ""}}</p></div>
<div class="form-group"><label for="sb-pass">{{t "selfbackup.passphrase" "Encryption password"}}</label>
<input id="sb-pass" type="password" name="backup_encryption_password" value="{{.O.Settings.Passphrase}}" autocomplete="new-password">
<p class="opacity-70">{{t "selfbackup.passphrase_hint" ""}}</p></div></div>
<button type="submit" class="btn btn-primary btn-icon-only" aria-label="{{t "selfbackup.save" "Save"}}" title="{{t "selfbackup.save" "Save"}}"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></form>
{{if and .O.RunAction .O.Settings.SelfHosted}}<form method="post" action="{{.O.RunAction}}" class="inline-form mt-15" data-swap data-swap-ok="{{t "selfbackup.started" "Backup started"}}">{{if .O.CSRFName}}<input type="hidden" name="{{.O.CSRFName}}" value="{{.O.CSRFValue}}">{{end}}<button type="submit" class="btn btn-secondary">{{t "selfbackup.run_now" "Back up now"}}</button></form>{{end}}
</section><script src="/static/ui/ui-fields.js" defer></script>`

func (o PanelOptions) tr(key, fallback string) string {
	if o.T == nil {
		return fallback
	}
	if v := o.T(key); v != "" && v != key {
		return v
	}
	return fallback
}

func Panel(o PanelOptions) template.HTML {
	tpl, err := template.New("selfbackup").Funcs(template.FuncMap{
		"t": func(key, fallback string) string { return o.tr(key, fallback) },
	}).Parse(panelHTML)
	if err != nil {
		logger.Error("selfbackup: panel template is invalid: %v", err)
		return ""
	}
	var buf bytes.Buffer
	data := struct {
		O           PanelOptions
		Placeholder string
		Branch      string
	}{o, RepoPlaceholder, o.Settings.EffectiveBranch()}
	if err := tpl.Execute(&buf, data); err != nil {
		logger.Error("selfbackup: rendering the panel failed: %v", err)
		return ""
	}
	return template.HTML(buf.String())
}

type Handler struct {
	Get     func(key string) string
	Set     func(values map[string]string) error
	Enqueue func() error
	T       func(r *http.Request, key string) string
	After   func(r *http.Request, values map[string]string)
}

func (h *Handler) tr(r *http.Request, key string) string {
	if h.T != nil {
		if v := h.T(r, key); v != "" {
			return v
		}
	}
	return key
}

func writeJSON(w http.ResponseWriter, status int, body map[string]string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		logger.Error("selfbackup: writing the json answer failed: %v", err)
	}
}

func (h *Handler) Save(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		logger.Error("selfbackup: parsing the save form failed: %v", err)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": h.tr(r, "selfbackup.err_form")})
		return
	}
	mode := r.FormValue(KeyMode)
	if mode != ModeSelfHosted {
		mode = ModeHosted
	}
	form := Load(func(k string) string {
		if k == KeyMode {
			return mode
		}
		return r.FormValue(k)
	})
	if err := form.Validate(); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": h.tr(r, "selfbackup."+err.Error())})
		return
	}
	values := map[string]string{
		KeyMode:       mode,
		KeyRepoURL:    form.RepoURL,
		KeyBranch:     form.Branch,
		KeyToken:      form.Token,
		KeyPassphrase: form.Passphrase,
	}
	for k := range values {
		if _, sent := r.Form[k]; !sent && k != KeyMode {
			delete(values, k)
		}
	}
	auditlog.Observe(r, "backup settings", func(context.Context) (map[string]any, error) {
		now := make(map[string]any, len(values))
		for k := range values {
			now[k] = h.Get(k)
		}
		return now, nil
	})
	if err := h.Set(values); err != nil {
		logger.Error("selfbackup: saving the backup settings failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": h.tr(r, "selfbackup.err_save")})
		return
	}
	if h.After != nil {
		h.After(r, values)
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": h.tr(r, "selfbackup.saved")})
}

func (h *Handler) RunNow(w http.ResponseWriter, r *http.Request) {
	if !Load(h.Get).SelfHosted() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": h.tr(r, "selfbackup.err_not_self")})
		return
	}
	if h.Enqueue == nil {
		logger.Error("selfbackup: manual backup requested but no worker is wired")
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": h.tr(r, "selfbackup.err_start")})
		return
	}
	if err := h.Enqueue(); err != nil {
		logger.Error("selfbackup: manual backup enqueue failed: %v", err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": h.tr(r, "selfbackup.err_start")})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": h.tr(r, "selfbackup.started")})
}
