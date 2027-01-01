package mail

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"

	gomail "github.com/wneessen/go-mail"
)

func (s Settings) sendSMTP(ctx context.Context, m Message) error {
	mail := gomail.NewMsg(gomail.WithNoDefaultUserAgent())
	if err := mail.FromFormat(s.FromName, s.From); err != nil {
		return fmt.Errorf("sender; %w", err)
	}
	if err := mail.To(m.To); err != nil {
		return fmt.Errorf("recipient; %w", err)
	}

	_, domain, _ := strings.Cut(s.From, "@")
	mail.SetMessageIDWithValue(m.id + "@" + domain)
	mail.SetDate()
	mail.Subject(m.Subject)
	mail.SetGenHeader("Auto-Submitted", "auto-generated")
	mail.SetBodyString(gomail.TypeTextPlain, m.Text)
	if m.HTML != "" {
		mail.AddAlternativeString(gomail.TypeTextHTML, m.HTML)
	}

	options := []gomail.Option{gomail.WithPort(s.Port), gomail.WithTimeout(timeout)}
	switch s.Security {
	case TLS:
		options = append(options, gomail.WithSSL())
	case None:
		options = append(options, gomail.WithTLSPolicy(gomail.NoTLS))
	default:
		// It never goes on without encryption.
		options = append(options, gomail.WithTLSPolicy(gomail.TLSMandatory))
	}
	if s.Username != "" {
		auth := gomail.SMTPAuthAutoDiscover
		if s.Security == None {
			// Only on this computer, see check.
			auth = gomail.SMTPAuthPlainNoEnc
		}
		options = append(options,
			gomail.WithSMTPAuth(auth), gomail.WithUsername(s.Username), gomail.WithPassword(s.Password))
	}

	client, err := gomail.NewClient(s.Host, options...)
	if err != nil {
		return fmt.Errorf("mail server; %w", err)
	}

	if err := client.DialAndSendWithContext(ctx, mail); err != nil {
		err = fmt.Errorf("mail server; %w", err)

		var (
			refused *gomail.SendError
			network net.Error
		)
		if (errors.As(err, &refused) && refused.IsTemp()) || errors.As(err, &network) {
			return temporary{err}
		}

		return err
	}

	return nil
}
