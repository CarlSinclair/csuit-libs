package account

import (
	"bytes"
	"html/template"

	"github.com/CarlSinclair/csuit-libs/logger"
)

// ProfileImage is one of the two pictures of a ProfileMedia. An image without a
// Form is sent by the product's own script, which finds it by Input and Remove.
type ProfileImage struct {
	URL    string
	Form   template.HTMLAttr
	Fields map[string]string
	Input  template.HTMLAttr // on the file field, which is named "file"
	Remove template.HTMLAttr // on the button that removes it, by default name="remove"
}

// ProfileMedia is the banner of a profile with the photo over its edge, as others
// see them, with the buttons to upload and remove each of them on the picture.
type ProfileMedia struct {
	T       func(key string) string
	Initial string
	Banner  ProfileImage
	Photo   ProfileImage
}

var profileMediaTmpl = template.Must(template.New("profile_media").Parse(`
{{- define "tools"}}{{if .I.Form}}<form {{.I.Form}} class="profile-media-tools">{{range $k, $v := .I.Fields}}<input type="hidden" name="{{$k}}" value="{{$v}}">{{end}}{{else}}<div class="profile-media-tools">{{end -}}
<label class="profile-media-tool" title="{{.Pick}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-upload"></use></svg><input type="file" name="file" accept="image/jpeg,image/png,image/gif,image/webp" aria-label="{{.Pick}}" {{.I.Input}}></label>
{{- if .I.URL}}<button {{if .I.Remove}}type="button" {{.I.Remove}}{{else}}type="submit" name="remove" value="1"{{end}} class="profile-media-tool profile-media-remove" title="{{.Drop}}" aria-label="{{.Drop}}"><svg class="icon" aria-hidden="true"><use href="/static/ui/ui-icons.svg#fa-trash"></use></svg></button>{{end -}}
{{if .I.Form}}</form>{{else}}</div>{{end}}{{end -}}
<div class="profile-media">
<div class="profile-media-banner" data-profile-image="banner">{{with .Banner.I.URL}}<img src="{{.}}" alt="">{{end}}{{template "tools" .Banner}}</div>
<div class="profile-media-photo" data-profile-image="photo">{{if .Photo.I.URL}}<img src="{{.Photo.I.URL}}" alt="">{{else}}<span class="profile-media-initial" aria-hidden="true">{{.Initial}}</span>{{end}}{{template "tools" .Photo}}</div>
</div>`))

// HTML renders the pictures.
func (p ProfileMedia) HTML() template.HTML {
	type slot struct {
		I          ProfileImage
		Pick, Drop string
	}
	name := func(i ProfileImage, what string) slot {
		pick := "acct.add_" + what
		if i.URL != "" {
			pick = "acct.change_" + what
		}
		return slot{i, p.T(pick), p.T("acct.remove_" + what)}
	}
	var b bytes.Buffer
	if err := profileMediaTmpl.Execute(&b, map[string]any{"Initial": p.Initial, "Banner": name(p.Banner, "banner"), "Photo": name(p.Photo, "photo")}); err != nil {
		logger.Error("account: rendering the profile pictures failed: %v", err)
		return ""
	}
	return template.HTML(b.String())
}
