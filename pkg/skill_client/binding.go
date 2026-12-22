package skill_client

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	problem "github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/helpers/problem"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/models"
)

// maxBodyBytes is de maximale grootte van een request body.
const maxBodyBytes = 256 * 1024

// bindError is een fout bij het inlezen of valideren van een request. Het
// resultaat is een 400 met één foutregel; de teksten zijn gelijk aan die van
// de vorige implementatie (gin + tonic + validator).
type bindError struct{ msg string }

func (e bindError) Error() string { return e.msg }

// fieldError is één mislukte validatieregel, zoals go-playground/validator
// hem rapporteerde.
type fieldError struct {
	namespace, field, tag string
}

func (e fieldError) String() string {
	return fmt.Sprintf("Key: '%s' Error:Field validation for '%s' failed on the '%s' tag", e.namespace, e.field, e.tag)
}

func validationError(prefix string, errs []fieldError) error {
	if len(errs) == 0 {
		return nil
	}
	lines := make([]string, len(errs))
	for i, e := range errs {
		lines[i] = e.String()
	}
	return bindError{msg: prefix + strings.Join(lines, "\n")}
}

// ---- Query parameters ----

// query leest query parameters: lege waarden tellen niet mee, een parameter
// mag (behalve bij lijsten) maar één keer voorkomen.
type query struct {
	values url.Values
	typ    string // naam van het Go-type, voor foutmeldingen
	err    error
}

func newQuery(r *http.Request, typ string) *query {
	return &query{values: r.URL.Query(), typ: typ}
}

func (q *query) list(name string) []string {
	var out []string
	for _, v := range q.values[name] {
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}

func (q *query) single(name, field string) (string, bool) {
	if q.err != nil {
		return "", false
	}
	vals := q.list(name)
	switch len(vals) {
	case 0:
		return "", false
	case 1:
		return vals[0], true
	default:
		q.err = bindError{msg: fmt.Sprintf("binding error on field '%s' of type '%s': multiple values not supported", field, q.typ)}
		return "", false
	}
}

func (q *query) int(name, field string, dst *int) {
	v, ok := q.single(name, field)
	if !ok {
		return
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		q.err = bindError{msg: fmt.Sprintf("expected '%s' to be of type int", name)}
		return
	}
	*dst = int(n)
}

func (q *query) string(name, field string, dst *string) {
	if v, ok := q.single(name, field); ok {
		*dst = v
	}
}

func (q *query) strings(name string, dst *[]string) {
	if q.err != nil {
		return
	}
	if vals := q.list(name); len(vals) > 0 {
		*dst = vals
	}
}

// validatePaging controleert page (minimaal 1) en perPage (1 t/m 100); 0
// betekent "niet opgegeven".
func validatePaging(typ string, page, perPage int) []fieldError {
	var errs []fieldError
	if page != 0 && page < 1 {
		errs = append(errs, fieldError{typ + ".Page", "Page", "min"})
	}
	switch {
	case perPage == 0:
	case perPage < 1:
		errs = append(errs, fieldError{typ + ".PerPage", "PerPage", "min"})
	case perPage > 100:
		errs = append(errs, fieldError{typ + ".PerPage", "PerPage", "max"})
	}
	return errs
}

func bindListParams(r *http.Request, p *models.ListParams) error {
	q := newQuery(r, "ListParams")
	q.int("page", "Page", &p.Page)
	q.int("perPage", "PerPage", &p.PerPage)
	if q.err != nil {
		return q.err
	}
	return validationError("binding error: ", validatePaging("ListParams", p.Page, p.PerPage))
}

func bindListSkillsParams(r *http.Request, p *models.ListSkillsParams) error {
	q := newQuery(r, "ListSkillsParams")
	q.int("page", "Page", &p.Page)
	q.int("perPage", "PerPage", &p.PerPage)
	if q.err != nil {
		return q.err
	}
	if err := bindSkillFiltersParams(r, &p.SkillFiltersParams); err != nil {
		return err
	}
	return validationError("binding error: ", validatePaging("ListSkillsParams", p.Page, p.PerPage))
}

func bindSkillFiltersParams(r *http.Request, p *models.SkillFiltersParams) error {
	q := newQuery(r, "SkillFiltersParams")
	q.string("q", "Query", &p.Query)
	q.strings("plugin", &p.Plugin)
	q.strings("source", &p.Source)
	q.strings("organisation", &p.Organisation)
	return q.err
}

func bindIdParams(r *http.Request, p *models.IdParams) error {
	p.Id = r.PathValue("id")
	return nil
}

// ---- Body ----

// decodeBody leest een JSON body. Een lege body is geen fout: dan blijft dst
// leeg en wordt hij ook niet gevalideerd (validate is dan false).
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) (bool, error) {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if r.ContentLength == 0 || r.Method == http.MethodGet {
		return false, nil
	}
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return false, nil
		}
		return false, bindError{msg: "binding error: error parsing request body: " + err.Error()}
	}
	return true, nil
}

const bodyErrorPrefix = "binding error: error parsing request body: "

func bindSourceInput(w http.ResponseWriter, r *http.Request, p *models.SourceInput) error {
	ok, err := decodeBody(w, r, p)
	if err != nil || !ok {
		return err
	}
	var errs []fieldError
	switch {
	case p.Type == "":
		errs = append(errs, fieldError{"SourceInput.Type", "Type", "required"})
	case !slices.Contains([]models.SourceType{models.SourceTypeMarketplace, models.SourceTypePlugin, models.SourceTypeSkill}, p.Type):
		errs = append(errs, fieldError{"SourceInput.Type", "Type", "oneof"})
	}
	errs = append(errs, requiredURL("SourceInput", "Url", p.Url)...)
	errs = append(errs, requiredURL("SourceInput", "OrganisationUri", p.OrganisationUri)...)
	return validationError(bodyErrorPrefix, errs)
}

func bindOrganisation(w http.ResponseWriter, r *http.Request, p *models.Organisation) error {
	ok, err := decodeBody(w, r, p)
	if err != nil || !ok {
		return err
	}
	return validationError(bodyErrorPrefix, requiredURL("Organisation", "Uri", p.Uri))
}

func requiredURL(typ, field, value string) []fieldError {
	switch {
	case value == "":
		return []fieldError{{typ + "." + field, field, "required"}}
	case !isURL(value):
		return []fieldError{{typ + "." + field, field, "url"}}
	}
	return nil
}

// isURL volgt de url-regel van go-playground/validator: een schema plus een
// host, fragment of opaque deel (bij file: een pad).
func isURL(s string) bool {
	s = strings.ToLower(s)
	if s == "" {
		return false
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" {
		return false
	}
	if u.Scheme == "file" {
		return u.Path != "" && u.Path != "/"
	}
	return u.Host != "" || u.Fragment != "" || u.Opaque != ""
}

// ---- Responses ----

const (
	contentTypeJSON    = "application/json; charset=utf-8"
	contentTypeProblem = "application/problem+json"
)

// writeJSON schrijft v als compacte JSON. Een eerder gezet Content-Type
// (bijv. problem+json) blijft staan.
func writeJSON(w http.ResponseWriter, status int, v any) {
	if w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", contentTypeJSON)
	}
	body, err := json.Marshal(v)
	if err != nil {
		slog.Error("response kon niet naar JSON", "error", err)
		w.WriteHeader(status)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeProblem(w http.ResponseWriter, p problem.ProblemJSON) {
	w.Header().Set("Content-Type", contentTypeProblem)
	writeJSON(w, p.Status, p)
}

// writeError zet een fout om naar een problem+json response: bind- en
// validatiefouten worden 400, eigen problems gaan ongewijzigd door en al het
// andere wordt 500.
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var be bindError
	if errors.As(err, &be) {
		in := "body"
		if r.Method == http.MethodGet {
			in = "query"
		}
		writeProblem(w, problem.NewBadRequest("Request validation failed", problem.ErrorDetail{
			In:       in,
			Location: "#/",
			Code:     "invalid",
			Detail:   be.Error(),
		}))
		return
	}

	var p problem.ProblemJSON
	if errors.As(err, &p) {
		writeProblem(w, p)
		return
	}

	slog.ErrorContext(r.Context(), "request mislukt", "method", r.Method, "path", r.URL.Path, "error", err)
	writeProblem(w, problem.NewInternalServerError("Internal server error"))
}

// endpoint koppelt binding, handler en response aan elkaar.
func endpoint[P, T any](status int, bind func(http.ResponseWriter, *http.Request, *P) error, fn func(http.ResponseWriter, *http.Request, *P) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var p P
		if err := bind(w, r, &p); err != nil {
			writeError(w, r, err)
			return
		}
		out, err := fn(w, r, &p)
		if err != nil {
			writeError(w, r, err)
			return
		}
		writeJSON(w, status, out)
	}
}

// fromRequest maakt van een binder zonder body een binder voor endpoint.
func fromRequest[P any](bind func(*http.Request, *P) error) func(http.ResponseWriter, *http.Request, *P) error {
	return func(_ http.ResponseWriter, r *http.Request, p *P) error { return bind(r, p) }
}
