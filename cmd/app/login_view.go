package main

import (
	"strings"

	"charm.land/lipgloss/v2"
)

const loginKeyColumn = len("[Enter]  ")

func (offer *loginOffer) screenSections(serverText string) []string {
	if address := addressOf(offer.server); address != "" {
		serverText = address
	}
	title := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true).Render("Argo CD needs you to log in.")
	sections := []string{"", authRequiredBadge(), "", title, ""}
	sections = append(sections, offer.keyLines()...)
	if offer.becomesCurrent {
		sections = append(sections, "",
			statusStyle.Render("Login also makes this the"),
			statusStyle.Render("current argocd context."))
	}
	return append(sections, "", statusStyle.Render("Server: "+serverText))
}

func (offer *loginOffer) keyLines() []string {
	if offer.identity.method == loginMethodUnknown {
		return []string{loginKeyLine("Enter", "log in with a password"), loginKeyLine("s", "log in with SSO")}
	}
	return []string{loginKeyLine("Enter", "log in")}
}

func loginKeyLine(key, action string) string {
	label := "[" + key + "]"
	highlight := lipgloss.NewStyle().Foreground(yellowBright).Bold(true)
	return highlight.Render(label) + strings.Repeat(" ", loginKeyColumn-len(label)) + statusStyle.Render(action)
}
