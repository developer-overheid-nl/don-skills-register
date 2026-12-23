package skill_client

import (
	"net/http"

	"github.com/developer-overheid-nl/don-register-common/v2/httpserver"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/handler"
)

// openAPIPath is het pad van de OAS: api/openapi.json is het contract
// (design-first) en wordt ongewijzigd geserveerd.
const openAPIPath = "./api/openapi.json"

// NewRouter bouwt de HTTP API op de gedeelde httpserver-router (net/http
// met CORS, API-Version, logging, recovery en problem+json voor 404/405).
// Paden, methodes, statuscodes en headers staan in api/openapi.json;
// TestContract en TestResponsesMatchOpenAPI bewaken dat de implementatie
// daaraan voldoet.
func NewRouter(apiVersion string, controller *handler.SkillController) *httpserver.Router {
	rt := httpserver.New(apiVersion, httpserver.Options{
		CORS: httpserver.CORSOptions{
			AllowHeaders:  []string{"Origin", "Content-Length", "Content-Type", "Authorization", "API-Version", "X-Api-Key"},
			ExposeHeaders: []string{"API-Version", "Link", "Total-Count", "Total-Pages", "Per-Page", "Current-Page"},
		},
	})

	// Skills
	rt.Handle(http.MethodGet, "/v1/skills",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindListSkillsParams), controller.ListSkills))
	rt.Handle(http.MethodGet, "/v1/skills/filters",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindSkillFiltersParams), controller.ListSkillFilters))
	rt.Handle(http.MethodGet, "/v1/skills/{id}",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindIdParams), controller.RetrieveSkill))
	rt.HandleFunc(http.MethodGet, "/v1/skills/{id}/skill.md", controller.RetrieveSkillContent)

	// Sources
	rt.Handle(http.MethodGet, "/v1/sources",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindListParams), controller.ListSources))
	rt.Handle(http.MethodGet, "/v1/sources/{id}",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindIdParams), controller.RetrieveSource))
	rt.Handle(http.MethodPost, "/v1/sources",
		httpserver.Endpoint(http.StatusCreated, bindSourceInput, controller.CreateSource))

	// Organisations
	rt.Handle(http.MethodGet, "/v1/organisations",
		httpserver.Endpoint(http.StatusOK, httpserver.FromRequest(bindListParams), controller.ListOrganisations))
	rt.Handle(http.MethodPost, "/v1/organisations",
		httpserver.Endpoint(http.StatusCreated, bindOrganisation, controller.CreateOrganisation))

	// OAS, ook voor HEAD.
	rt.HandleFunc(http.MethodGet, "/v1/openapi.json", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, openAPIPath)
	})
	rt.AllowHead("/v1/openapi.json")

	return rt
}
