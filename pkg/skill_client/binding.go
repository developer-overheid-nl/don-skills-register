package skill_client

import (
	"net/http"

	"github.com/developer-overheid-nl/don-register-common/v2/httpserver"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/models"
)

// Binders per parametertype. De foutmeldingen zijn gelijk aan die van de
// vorige implementatie (gin + tonic + validator); de gedeelde helpers in
// httpserver zorgen daarvoor.

func bindListParams(r *http.Request, p *models.ListParams) error {
	q := httpserver.NewQuery(r, "ListParams")
	q.Int("page", "Page", &p.Page)
	q.Int("perPage", "PerPage", &p.PerPage)
	if err := q.Err(); err != nil {
		return err
	}
	return httpserver.ValidationError(httpserver.QueryErrorPrefix, httpserver.ValidatePaging("ListParams", p.Page, p.PerPage))
}

func bindListSkillsParams(r *http.Request, p *models.ListSkillsParams) error {
	q := httpserver.NewQuery(r, "ListSkillsParams")
	q.Int("page", "Page", &p.Page)
	q.Int("perPage", "PerPage", &p.PerPage)
	if err := q.Err(); err != nil {
		return err
	}
	if err := bindSkillFiltersParams(r, &p.SkillFiltersParams); err != nil {
		return err
	}
	return httpserver.ValidationError(httpserver.QueryErrorPrefix, httpserver.ValidatePaging("ListSkillsParams", p.Page, p.PerPage))
}

func bindSkillFiltersParams(r *http.Request, p *models.SkillFiltersParams) error {
	q := httpserver.NewQuery(r, "SkillFiltersParams")
	q.String("q", "Query", &p.Query)
	q.Strings("plugin", &p.Plugin)
	q.Strings("source", &p.Source)
	q.Strings("organisation", &p.Organisation)
	return q.Err()
}

func bindIdParams(r *http.Request, p *models.IdParams) error {
	p.Id = r.PathValue("id")
	return nil
}

func bindSourceInput(w http.ResponseWriter, r *http.Request, p *models.SourceInput) error {
	ok, err := httpserver.DecodeJSON(w, r, p)
	if err != nil || !ok {
		return err
	}
	errs := httpserver.OneOf("SourceInput", "Type", p.Type,
		models.SourceTypeMarketplace, models.SourceTypePlugin, models.SourceTypeSkill)
	errs = append(errs, httpserver.RequiredURL("SourceInput", "Url", p.Url)...)
	errs = append(errs, httpserver.RequiredURL("SourceInput", "OrganisationUri", p.OrganisationUri)...)
	return httpserver.ValidationError(httpserver.BodyErrorPrefix, errs)
}

func bindOrganisation(w http.ResponseWriter, r *http.Request, p *models.Organisation) error {
	ok, err := httpserver.DecodeJSON(w, r, p)
	if err != nil || !ok {
		return err
	}
	return httpserver.ValidationError(httpserver.BodyErrorPrefix, httpserver.RequiredURL("Organisation", "Uri", p.Uri))
}
