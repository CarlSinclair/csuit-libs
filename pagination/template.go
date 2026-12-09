package pagination

const Template = `{{ define "pagination" }}
{{ if . }}
    {{ if gt .TotalPages 1 }}
    <nav class="pagination flex gap-10 items-center flex-wrap" aria-label="{{ .NavLabel }}">
        {{ if .HasPrev }}
            <a href="{{ .PrevURL }}" class="btn btn-secondary btn-icon-only" aria-label="{{ .PrevLabel }}" data-pagination-link="1"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-chevron-left"></use></svg></a>
        {{ end }}

        <div class="pagination-pages flex gap-10 items-center flex-wrap">
            {{ range .Pages }}
                {{ if .IsCurrent }}
                    <span class="btn btn-primary" aria-current="page">{{ .Number }}</span>
                {{ else }}
                    <a href="{{ .URL }}" class="btn btn-secondary" aria-label="{{ printf $.PageLabel .Number }}" data-pagination-link="1">{{ .Number }}</a>
                {{ end }}
            {{ end }}
        </div>

        {{ if .HasNext }}
            <a href="{{ .NextURL }}" class="btn btn-secondary btn-icon-only" aria-label="{{ .NextLabel }}" data-pagination-link="1"><svg class="icon"><use href="/static/ui/ui-icons.svg#fa-chevron-right"></use></svg></a>
        {{ end }}

        <span class="pagination-summary">{{ .CurrentPage }} / {{ .TotalPages }}</span>
    </nav>
    {{ end }}
{{ end }}
{{ end }}`
