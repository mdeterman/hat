// Package ui holds the org picker and the small bits of terminal styling.
package ui

import (
	"errors"
	"os"

	"github.com/charmbracelet/huh"
	"github.com/charmbracelet/lipgloss"
	"golang.org/x/term"

	"github.com/mdeterman/hat/internal/config"
)

// ErrAborted is returned when the picker is cancelled.
var ErrAborted = errors.New("aborted")

var named = map[string]string{
	"black": "0", "red": "1", "green": "2", "yellow": "3",
	"blue": "4", "magenta": "5", "cyan": "6", "white": "7",
}

// OrgStyle is the bold style in the org's color.
func OrgStyle(o *config.Org) lipgloss.Style {
	s := lipgloss.NewStyle().Bold(true)
	if o == nil || o.Color == "" {
		return s
	}
	c := o.Color
	if n, ok := named[c]; ok {
		c = n
	}
	return s.Foreground(lipgloss.Color(c))
}

var (
	Dim   = lipgloss.NewStyle().Faint(true)
	Green = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	Amber = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	Red   = lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
)

// Pick asks which org to switch to.
func Pick(cfg *config.Config, current string) (*config.Org, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return nil, errors.New("no org given and not a terminal; pass one of the org names")
	}
	opts := make([]huh.Option[string], 0, len(cfg.Orgs))
	for _, o := range cfg.Orgs {
		label := OrgStyle(o).Render(o.Name)
		if o.Description != "" {
			label += "  " + Dim.Render(o.Description)
		}
		if o.Name == current {
			label += Dim.Render("  (current)")
		}
		opts = append(opts, huh.NewOption(label, o.Name))
	}
	choice := current
	err := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().Title("Switch org").Options(opts...).Value(&choice),
	)).WithOutput(os.Stderr).Run()
	if errors.Is(err, huh.ErrUserAborted) {
		return nil, ErrAborted
	}
	if err != nil {
		return nil, err
	}
	return cfg.Find(choice), nil
}
