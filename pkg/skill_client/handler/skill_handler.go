package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	commonpagination "github.com/developer-overheid-nl/don-register-common/pagination"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/helpers/problem"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/models"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/services"
)

type SkillController struct {
	Service *services.SkillService
}

func NewSkillController(s *services.SkillService) *SkillController {
	return &SkillController{Service: s}
}

// ListSkills handles GET /skills
func (c *SkillController) ListSkills(w http.ResponseWriter, r *http.Request, p *models.ListSkillsParams) ([]models.SkillSummary, error) {
	p.Page, p.PerPage = normalizePagination(p.Page, p.PerPage)
	skills, pagination, err := c.Service.ListSkills(r.Context(), p)
	if err != nil {
		return nil, err
	}
	commonpagination.SetHeaders(r, w.Header().Set, pagination)
	return skills, nil
}

// ListSkillFilters handles GET /skills/filters
func (c *SkillController) ListSkillFilters(_ http.ResponseWriter, r *http.Request, p *models.SkillFiltersParams) ([]models.FilterGroup, error) {
	return c.Service.GetSkillFilters(r.Context(), p)
}

// RetrieveSkill handles GET /skills/{id}
func (c *SkillController) RetrieveSkill(_ http.ResponseWriter, r *http.Request, p *models.IdParams) (*models.SkillDetail, error) {
	return c.Service.RetrieveSkill(r.Context(), p.Id)
}

// RetrieveSkillContent handles GET /skills/{id}/skill.md en geeft de ruwe
// markdown terug.
func (c *SkillController) RetrieveSkillContent(w http.ResponseWriter, r *http.Request) {
	content, err := c.Service.RetrieveSkillContent(r.Context(), r.PathValue("id"))
	if err != nil {
		var p problem.ProblemJSON
		if !errors.As(err, &p) {
			p = problem.NewInternalServerError("Internal server error")
		}
		body, _ := json.Marshal(p)
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(p.Status)
		_, _ = w.Write(body)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(content))
}

// ListSources handles GET /sources
func (c *SkillController) ListSources(w http.ResponseWriter, r *http.Request, p *models.ListParams) ([]models.Source, error) {
	p.Page, p.PerPage = normalizePagination(p.Page, p.PerPage)
	sources, pagination, err := c.Service.ListSources(r.Context(), p)
	if err != nil {
		return nil, err
	}
	commonpagination.SetHeaders(r, w.Header().Set, pagination)
	return sources, nil
}

// RetrieveSource handles GET /sources/{id}
func (c *SkillController) RetrieveSource(_ http.ResponseWriter, r *http.Request, p *models.IdParams) (*models.Source, error) {
	return c.Service.RetrieveSource(r.Context(), p.Id)
}

// CreateSource handles POST /sources
func (c *SkillController) CreateSource(_ http.ResponseWriter, r *http.Request, body *models.SourceInput) (*models.Source, error) {
	return c.Service.CreateSource(r.Context(), *body)
}

// ListOrganisations handles GET /organisations
func (c *SkillController) ListOrganisations(w http.ResponseWriter, r *http.Request, p *models.ListParams) ([]models.Organisation, error) {
	p.Page, p.PerPage = normalizePagination(p.Page, p.PerPage)
	orgs, pagination, err := c.Service.ListOrganisations(r.Context(), p)
	if err != nil {
		return nil, err
	}
	commonpagination.SetHeaders(r, w.Header().Set, pagination)
	return orgs, nil
}

// CreateOrganisation handles POST /organisations
func (c *SkillController) CreateOrganisation(_ http.ResponseWriter, r *http.Request, body *models.Organisation) (*models.Organisation, error) {
	return c.Service.CreateOrganisation(r.Context(), body)
}

func normalizePagination(page, perPage int) (int, int) {
	return commonpagination.Normalize(page, perPage, 20, 100)
}
