package mail

import (
	"errors"
	"fmt"
	"net/mail"
	"net/netip"
	"net/url"
	"strings"
)

// ErrInvalid is around messages for the administrator.
var ErrInvalid = errors.New("invalid")

// Provider is how mails get out.
type Provider string

const (
	SMTP Provider = "smtp"
	// Nightmail is https://nightmail.dev, or one's own installation of it.
	Nightmail Provider = "nightmail"
)

// Security is how a connection to an SMTP server is encrypted.
type Security string

const (
	// StartTLS begins without encryption, and goes on only with it.
	StartTLS Security = "starttls"
	TLS      Security = "tls"
	None     Security = "none"
)

// NightmailURL is the service that anyone can use.
const NightmailURL = "https://nightmail.dev"

// Settings say how to send mails.
type Settings struct {
	Enabled  bool     `json:"enabled"`
	Provider Provider `json:"provider"`
	From     string   `json:"from"`
	FromName string   `json:"from_name"`

	Host     string   `json:"host"`
	Port     int      `json:"port"`
	Security Security `json:"security"`
	Username string   `json:"username"`
	Password string   `json:"password"`

	URL string `json:"url"`
	Key string `json:"key"`
}

// Defaults are for the form.
func Defaults() Settings {
	return Settings{Provider: SMTP, FromName: "kod.cafe", Port: 587, Security: StartTLS, URL: NightmailURL}
}

// keep takes the secrets that were left empty from the old settings. But
// another server must not get them.
func (s Settings) keep(old Settings) Settings {
	if s.Password == "" && s.Username != "" && s.Username == old.Username && s.Host == old.Host && s.Port == old.Port {
		s.Password = old.Password
	}
	if s.Key == "" && s.URL == old.URL {
		s.Key = old.Key
	}

	return s
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrInvalid}, args...)...)
}

// Address reads a plain email address. Others could look like one that they
// are not, or do harm in a header.
func Address(text string) (string, error) {
	text = strings.TrimSpace(text)
	plain := !strings.ContainsFunc(text, func(c rune) bool { return c <= ' ' || c > '~' })

	read, err := mail.ParseAddress(text)
	if err != nil || !plain || read.Address != text || len(text) > 254 {
		return "", invalid("this is no email address")
	}

	return text, nil
}

func isLocal(host string) bool {
	ip, err := netip.ParseAddr(host)

	return host == "localhost" || (err == nil && ip.IsLoopback())
}

func (s Settings) check() error {
	if _, err := Address(s.From); err != nil {
		return invalid("the sender is no email address")
	}
	if strings.ContainsAny(s.FromName, "\r\n\x00") || len(s.FromName) > 200 {
		return invalid("the name of the sender is not right")
	}

	switch s.Provider {
	case SMTP:
		return s.checkSMTP()
	case Nightmail:
		address, err := url.Parse(s.URL)
		if err != nil || address.Host == "" || address.User != nil || address.RawQuery != "" || address.Fragment != "" ||
			(address.Scheme != "https" && (address.Scheme != "http" || !isLocal(address.Hostname()))) {
			return invalid("the address of Nightmail has to start with https://")
		}
		if s.Key == "" {
			return invalid("the API key is missing")
		}

		return nil
	default:
		return invalid("there is no provider %q", s.Provider)
	}
}

func (s Settings) checkSMTP() error {
	if s.Host == "" || strings.ContainsAny(s.Host, " /@") {
		return invalid("the server needs a name such as smtp.example.com")
	}
	if s.Port < 1 || s.Port > 65535 {
		return invalid("the port is between 1 and 65535")
	}
	if (s.Username == "") != (s.Password == "") {
		return invalid("there has to be a username and a password, or none of both")
	}

	switch s.Security {
	case TLS, StartTLS:
	case None:
		if s.Username != "" && !isLocal(s.Host) {
			return invalid("the password would be sent without encryption")
		}
	default:
		return invalid("there is no encryption %q", s.Security)
	}

	return nil
}
