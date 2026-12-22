package skill_client

import (
	"net/http"

	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/handler"
)

// openAPIPath is het pad van de OAS: api/openapi.json is het contract
// (design-first) en wordt ongewijzigd geserveerd.
const openAPIPath = "./api/openapi.json"

// NewRouter bouwt de HTTP API. Paden, methodes, statuscodes en headers staan
// in api/openapi.json; TestContract en TestResponsesMatchOpenAPI bewaken dat
// de implementatie daaraan voldoet.
func NewRouter(apiVersion string, controller *handler.SkillController) *Router {
	rt := newRouter(apiVersion, corsConfig{
		allowHeaders:  []string{"Origin", "Content-Length", "Content-Type", "Authorization", "API-Version", "X-Api-Key"},
		exposeHeaders: []string{"API-Version", "Link", "Total-Count", "Total-Pages", "Per-Page", "Current-Page"},
	})

	// Skills
	rt.handle(http.MethodGet, "/v1/skills",
		endpoint(http.StatusOK, fromRequest(bindListSkillsParams), controller.ListSkills))
	rt.handle(http.MethodGet, "/v1/skills/filters",
		endpoint(http.StatusOK, fromRequest(bindSkillFiltersParams), controller.ListSkillFilters))
	rt.handle(http.MethodGet, "/v1/skills/{id}",
		endpoint(http.StatusOK, fromRequest(bindIdParams), controller.RetrieveSkill))
	rt.handle(http.MethodGet, "/v1/skills/{id}/skill.md",
		http.HandlerFunc(controller.RetrieveSkillContent))

	// Sources
	rt.handle(http.MethodGet, "/v1/sources",
		endpoint(http.StatusOK, fromRequest(bindListParams), controller.ListSources))
	rt.handle(http.MethodGet, "/v1/sources/{id}",
		endpoint(http.StatusOK, fromRequest(bindIdParams), controller.RetrieveSource))
	rt.handle(http.MethodPost, "/v1/sources",
		endpoint(http.StatusCreated, bindSourceInput, controller.CreateSource))

	// Organisations
	rt.handle(http.MethodGet, "/v1/organisations",
		endpoint(http.StatusOK, fromRequest(bindListParams), controller.ListOrganisations))
	rt.handle(http.MethodPost, "/v1/organisations",
		endpoint(http.StatusCreated, bindOrganisation, controller.CreateOrganisation))

	// OAS, ook voor HEAD.
	rt.handle(http.MethodGet, "/v1/openapi.json", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, openAPIPath)
	}))
	rt.allowHead("/v1/openapi.json")

	return rt
}
