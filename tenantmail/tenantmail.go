package tenantmail

import (
	"errors"
	"fmt"
	"html/template"
	"strings"

	"github.com/CarlSinclair/csuit-libs/emailkit"
	"github.com/CarlSinclair/csuit-libs/logger"
	"github.com/CarlSinclair/csuit-libs/mailer"
	"github.com/CarlSinclair/csuit-libs/tenantboot"
)

type Sender struct {
	Brand string
	m     *mailer.Mailer
}

func New(brand string) *Sender {
	s := &Sender{Brand: brand}
	s.m = mailer.New(func() (mailer.Config, error) {
		c := settings()
		if c.Host == "" {
			return mailer.Config{}, errors.New("SMTP is not configured for this app")
		}
		return c, nil
	})
	return s
}

func settings() mailer.Config {
	get := func(k string) string { return strings.TrimSpace(tenantboot.Getenv(k)) }
	return mailer.Config{Host: get("smtp_host"), Port: get("smtp_port"), User: get("smtp_user"), Pass: get("smtp_pass")}
}

func fromAddress() mailer.Sender {
	return mailer.Sender{
		Address: strings.TrimSpace(tenantboot.Getenv("smtp_from")),
	}
}

func (s *Sender) Configured() bool {
	return settings().Host != "" && fromAddress().Address != ""
}

type Mail struct {
	To      string
	Lang    string
	Subject string
	Title   string
	Body    string
	Link    string
	Button  string
}

func (s *Sender) Send(m Mail) error {
	from := fromAddress()
	if from.Address == "" {
		err := errors.New("SMTP from address is not configured for this app")
		logger.Error("%s mail to %q not sent, subject=%q: %v", s.Brand, m.To, m.Subject, err)
		return err
	}
	if tenant := strings.TrimSpace(tenantboot.Getenv("smtp_from_name")); tenant != "" && !strings.EqualFold(tenant, s.Brand) {
		from.Name = tenant + " - " + s.Brand
	} else {
		from.Name = s.Brand
	}
	th := emailkit.Platform(s.Brand)
	var body strings.Builder
	body.WriteString(`<h2 style="margin:0 0 16px;">` + template.HTMLEscapeString(m.Title) + `</h2>`)
	body.WriteString(`<p style="margin:0 0 24px;">` + template.HTMLEscapeString(m.Body) + `</p>`)
	text := m.Title + "\n\n" + m.Body
	if m.Link != "" {
		button := m.Button
		if button == "" {
			button = m.Link
		}
		body.WriteString(`<p style="margin:0 0 24px;"><a href="` + template.HTMLEscapeString(m.Link) + `" style="display:inline-block;padding:12px 24px;background:` + th.Primary + `;color:` + th.ButtonText + `;text-decoration:none;border-radius:6px;">` + template.HTMLEscapeString(button) + `</a></p>`)
		text += "\n\n" + button + ": " + m.Link
	}
	html := string(emailkit.Wrap(th, emailkit.Page{Lang: m.Lang, Title: m.Subject}, template.HTML(body.String())))
	err := s.m.Send(mailer.Message{To: m.To, From: from, Subject: m.Subject, HTML: html, Text: text})
	if err != nil {
		logger.Error("%s mail to %q failed, subject=%q: %v", s.Brand, m.To, m.Subject, err)
		return fmt.Errorf("send mail: %w", err)
	}
	logger.Info("%s mail sent to %q subject=%q", s.Brand, m.To, m.Subject)
	return nil
}
