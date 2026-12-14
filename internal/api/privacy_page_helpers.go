package api

import (
	"github.com/gofiber/fiber/v3"
	"github.com/sjfehlen/hearthcycle/internal/models"
	"github.com/sjfehlen/hearthcycle/internal/services"
)

func buildPrivacyPageData(messages map[string]string, backQuery string, user *models.User) fiber.Map {
	navigation := services.BuildPrivacyBackNavigation(backQuery, user != nil)
	data := fiber.Map{
		"Title":                  localizedPageTitle(messages, "meta.title.privacy", "HearthCycle | Privacy Policy"),
		"MetaDescription":        services.ResolvePrivacyMetaDescription(translateMessage(messages, "meta.description.privacy")),
		"BackPath":               navigation.BackPath,
		"BreadcrumbBackLabelKey": navigation.BreadcrumbBackLabelKey,
	}

	if user != nil {
		data["CurrentUser"] = user
	}
	return data
}
