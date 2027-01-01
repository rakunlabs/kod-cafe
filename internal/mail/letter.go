package mail

import (
	"bytes"
	_ "embed"
	"fmt"
	"html/template"
	"strings"
)

//go:embed letter.html
var letterHTML string

var letterTemplate = template.Must(template.New("letter").Parse(letterHTML))

// Letter is what a mail says. It becomes HTML, and text for programs and
// people that don't want that.
type Letter struct {
	// Server is the name of this one, and Home its address.
	Server, Home string

	Title string
	Lines []string
	// Name and Value stand out, such as a username.
	Name, Value string
	// Button leads to Link.
	Button, Link string
	// Notes are less important.
	Notes []string
}

// Message writes the letter to an address.
func (l Letter) Message(to, subject string) (Message, error) {
	var page bytes.Buffer
	if err := letterTemplate.Execute(&page, l); err != nil {
		return Message{}, fmt.Errorf("write mail; %w", err)
	}

	return Message{To: to, Subject: subject, Text: l.text(), HTML: page.String()}, nil
}

func (l Letter) text() string {
	parts := append([]string{l.Title}, l.Lines...)
	if l.Value != "" {
		parts = append(parts, l.Name+": "+l.Value)
	}
	if l.Link != "" {
		parts = append(parts, l.Button+":\n"+l.Link)
	}
	parts = append(parts, l.Notes...)

	return strings.Join(append(parts, "-- \n"+l.Server+"\n"+l.Home), "\n\n") + "\n"
}
