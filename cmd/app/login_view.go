package main

import "charm.land/lipgloss/v2"

func (offer *loginOffer) screenSections(serverText string) []string {
	if address := addressOf(offer.server); address != "" {
		serverText = address
	}
	title := lipgloss.NewStyle().Foreground(outOfSyncColor).Bold(true).Render("Argo CD needs you to log in.")
	sections := []string{"", authRequiredBadge(), "", title, ""}
	for _, line := range offer.keyLines() {
		sections = append(sections, statusStyle.Render(line))
	}
	if offer.becomesCurrent {
		sections = append(sections, "",
			statusStyle.Render("Login also makes this the"),
			statusStyle.Render("current argocd context."))
	}
	return append(sections, "", statusStyle.Render("Server: "+serverText))
}

func (offer *loginOffer) keyLines() []string {
	if offer.identity.method == loginMethodUnknown {
		return []string{"Enter  log in with a password", "s      log in with SSO"}
	}
	return []string{"Enter  log in"}
}
