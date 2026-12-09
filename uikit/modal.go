package uikit

const ModalTemplates = `{{define "modalhead"}}<a href="#" class="modal-close-overlay" aria-label="{{t .Lang "close"}}"></a>{{end}}
{{define "modalclose"}}<a href="#" class="close-x" aria-label="{{t .Lang "close"}}">&times;</a>{{end}}
{{define "cancelsave"}}<div class="modal-footer"><a href="#" class="btn btn-icon-only btn-secondary" aria-label="{{t .Lang "cancel"}}" title="{{t .Lang "cancel"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-x"></use></svg></a><button type="submit" class="btn-icon-only" aria-label="{{t .Lang "save"}}" title="{{t .Lang "save"}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-check"></use></svg></button></div>{{end}}`
