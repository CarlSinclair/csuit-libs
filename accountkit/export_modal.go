package accountkit

import (
	"html/template"

	"github.com/CarlSinclair/csuit-libs/exportkit"
)

// ExportModalID is the modal the "Download my data" button opens.
const ExportModalID = "accountExportModal"

// ExportModal is the confirmation every product shows before the data
// download starts. Panel includes it; a product that draws its own row calls
// this and renders the result on the page.
func ExportModal(o PanelOptions) template.HTML {
	if o.Prefix == "" {
		o.Prefix = "/account"
	}
	t := func(key, fallback string) string { return o.tr(key, fallback) }
	toggles := make([]exportkit.Toggle, 0, len(o.Include))
	for _, c := range o.Include {
		toggles = append(toggles, exportkit.Toggle{Name: c.Name, Label: c.Label, Checked: true})
	}
	if o.Subject.Admin && o.Subject.BusinessAdmin {
		toggles = append(toggles, exportkit.Toggle{Name: "business", Label: t("accountkit.export_business", "Include all business data"), Checked: false})
	}
	return exportkit.Modal(exportkit.ModalConfig{
		ID:      ExportModalID,
		Action:  o.Prefix + "/export",
		Title:   t("accountkit.export", "Download my data"),
		Help:    t("accountkit.export_hint", "A zip with everything we hold about you."),
		Submit:  t("accountkit.export", "Download my data"),
		Formats: []exportkit.Format{exportkit.FormatZIP},
		Toggles: toggles,
	}, o.T)
}
