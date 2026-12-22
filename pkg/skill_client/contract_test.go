package skill_client_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	api "github.com/developer-overheid-nl/don-skills-register/pkg/skill_client"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/database"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/handler"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/harvester"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/models"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/repositories"
	"github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/services"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

// Met -update-contract worden de verwachte responses opnieuw vastgelegd.
var updateContract = flag.Bool("update-contract", false, "leg testdata/contract.golden.json opnieuw vast")

const contractGolden = "testdata/contract.golden.json"

// contractResponse is wat een client van de API ziet: status, alle headers
// en de body, met dynamische waarden (ids, tijden, host) genormaliseerd.
type contractResponse struct {
	Status  int                 `json:"status"`
	Headers map[string][]string `json:"headers"`
	Body    string              `json:"body"`
}

type contractCase struct {
	name    string
	method  string
	path    string
	headers map[string]string
	body    string
	// server bepaalt de opzet: "" (gevulde database), "panic" (handler
	// zonder service) of "dbdown" (gesloten database).
	server string
}

func contractCases() []contractCase {
	const org = "https://identifier.overheid.nl/tooi/id/oorg/oorg10103"
	const otherOrg = "https://identifier.overheid.nl/tooi/id/oorg/oorg10000"
	origin := map[string]string{"Origin": "https://developer.overheid.nl"}
	preflight := map[string]string{
		"Origin":                         "https://developer.overheid.nl",
		"Access-Control-Request-Method":  "POST",
		"Access-Control-Request-Headers": "content-type,authorization",
	}
	jsonCT := map[string]string{"Content-Type": "application/json"}

	return []contractCase{
		// GET /v1/skills
		{name: "skills lijst", method: "GET", path: "/v1/skills"},
		{name: "skills paginering", method: "GET", path: "/v1/skills?perPage=1"},
		{name: "skills pagina 2", method: "GET", path: "/v1/skills?page=2&perPage=1"},
		{name: "skills pagina voorbij einde", method: "GET", path: "/v1/skills?page=9&perPage=1"},
		{name: "skills filters en zoekterm", method: "GET", path: "/v1/skills?q=api&plugin=p1&organisation=" + org},
		{name: "skills herhaalde en lege filterwaarden", method: "GET", path: "/v1/skills?plugin=p1&plugin=&plugin=onbekend"},
		{name: "skills komma wordt niet gesplitst", method: "GET", path: "/v1/skills?plugin=p1,p2"},
		{name: "skills source filter", method: "GET", path: "/v1/skills?source={sourceID}"},
		{name: "skills perPage 0 is default", method: "GET", path: "/v1/skills?perPage=0"},
		{name: "skills page 0 is default", method: "GET", path: "/v1/skills?page=0"},
		{name: "skills lege page", method: "GET", path: "/v1/skills?page="},
		{name: "skills page met plusteken", method: "GET", path: "/v1/skills?page=%2B1"},
		{name: "skills onbekende parameter", method: "GET", path: "/v1/skills?foo=bar"},
		{name: "skills perPage te groot", method: "GET", path: "/v1/skills?perPage=1000"},
		{name: "skills perPage 101", method: "GET", path: "/v1/skills?perPage=101"},
		{name: "skills perPage negatief", method: "GET", path: "/v1/skills?perPage=-1"},
		{name: "skills page negatief en perPage te groot", method: "GET", path: "/v1/skills?page=-1&perPage=101"},
		{name: "skills page geen getal", method: "GET", path: "/v1/skills?page=abc"},
		{name: "skills perPage geen getal", method: "GET", path: "/v1/skills?perPage=1.5"},
		{name: "skills page buiten bereik", method: "GET", path: "/v1/skills?page=99999999999999999999"},
		{name: "skills page dubbel", method: "GET", path: "/v1/skills?page=1&page=2"},
		{name: "skills q dubbel", method: "GET", path: "/v1/skills?q=a&q=b"},

		// GET /v1/skills/filters
		{name: "filters", method: "GET", path: "/v1/skills/filters"},
		{name: "filters met selectie", method: "GET", path: "/v1/skills/filters?plugin=p1&organisation=" + otherOrg},
		{name: "filters zonder resultaten", method: "GET", path: "/v1/skills/filters?q=bestaat-niet"},
		{name: "filters negeert page", method: "GET", path: "/v1/skills/filters?page=abc"},
		{name: "filters q dubbel", method: "GET", path: "/v1/skills/filters?q=a&q=b"},

		// GET /v1/skills/{id} en skill.md
		{name: "skill", method: "GET", path: "/v1/skills/s1"},
		{name: "skill onbekend", method: "GET", path: "/v1/skills/bestaat-niet"},
		{name: "skill.md", method: "GET", path: "/v1/skills/s1/skill.md"},
		{name: "skill.md onbekend", method: "GET", path: "/v1/skills/bestaat-niet/skill.md"},
		{name: "skill id met spatie", method: "GET", path: "/v1/skills/a%20b"},

		// /v1/sources
		{name: "sources lijst", method: "GET", path: "/v1/sources"},
		{name: "sources paginering", method: "GET", path: "/v1/sources?page=1&perPage=1"},
		{name: "sources perPage te groot", method: "GET", path: "/v1/sources?perPage=101"},
		{name: "sources page geen getal", method: "GET", path: "/v1/sources?page=x"},
		{name: "source", method: "GET", path: "/v1/sources/{sourceID}"},
		{name: "source onbekend", method: "GET", path: "/v1/sources/bestaat-niet"},
		{name: "source aanmaken", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"plugin","url":"https://github.com/org/repo/tree/main/plugins/geo","organisationUri":"` + org + `"}`},
		{name: "source aanmaken zonder content-type", method: "POST", path: "/v1/sources",
			body: `{"type":"skill","url":"https://github.com/org/losse-skill","organisationUri":"` + org + `"}`},
		{name: "source aanmaken met onbekende velden", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"skill","url":"https://github.com/org/extra","organisationUri":"` + org + `","foo":1}`},
		{name: "source dubbel", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"marketplace","url":"https://github.com/org/market","organisationUri":"` + org + `"}`},
		{name: "source onbekend type", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"repository","url":"https://github.com/org/x","organisationUri":"` + org + `"}`},
		{name: "source leeg object", method: "POST", path: "/v1/sources", headers: jsonCT, body: `{}`},
		{name: "source lege body", method: "POST", path: "/v1/sources", headers: jsonCT},
		{name: "source ongeldige json", method: "POST", path: "/v1/sources", headers: jsonCT, body: `{"type":`},
		{name: "source verkeerd json-type", method: "POST", path: "/v1/sources", headers: jsonCT, body: `{"type":5}`},
		{name: "source json array", method: "POST", path: "/v1/sources", headers: jsonCT, body: `[]`},
		{name: "source url geen url", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"skill","url":"geen-url","organisationUri":"geen-url"}`},
		{name: "source url zonder host", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"skill","url":"https:///pad","organisationUri":"mailto:a@b.nl"}`},
		{name: "source gitlab", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"skill","url":"https://gitlab.com/org/y","organisationUri":"` + org + `"}`},
		{name: "source body te groot", method: "POST", path: "/v1/sources", headers: jsonCT,
			body: `{"type":"skill","url":"https://github.com/org/y","organisationUri":"` + org + `","x":"` + strings.Repeat("a", 300*1024) + `"}`},

		// /v1/organisations
		{name: "organisaties", method: "GET", path: "/v1/organisations"},
		{name: "organisaties perPage negatief", method: "GET", path: "/v1/organisations?perPage=-1"},
		{name: "organisatie aanmaken", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + otherOrg + `"}`},
		{name: "organisatie dubbel", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + org + `"}`},
		{name: "organisatie geen url", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"geen-url"}`},
		{name: "organisatie leeg object", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{}`},
		{name: "organisatie lege body", method: "POST", path: "/v1/organisations", headers: jsonCT},

		// OAS
		{name: "openapi.json", method: "GET", path: "/v1/openapi.json"},
		{name: "openapi.json HEAD", method: "HEAD", path: "/v1/openapi.json"},
		{name: "openapi.json POST", method: "POST", path: "/v1/openapi.json"},

		// Routering: 404, 405 en trailing slashes
		{name: "onbekend pad", method: "GET", path: "/v1/plugins"},
		{name: "root", method: "GET", path: "/"},
		{name: "v1", method: "GET", path: "/v1"},
		{name: "hoofdletters", method: "GET", path: "/V1/skills"},
		{name: "dubbele slash", method: "GET", path: "/v1//skills"},
		{name: "DELETE sources", method: "DELETE", path: "/v1/sources"},
		{name: "PUT skill", method: "PUT", path: "/v1/skills/s1"},
		{name: "POST skills", method: "POST", path: "/v1/skills"},
		{name: "HEAD skills", method: "HEAD", path: "/v1/skills"},
		{name: "PATCH onbekend pad", method: "PATCH", path: "/v1/plugins"},
		{name: "GET skills slash", method: "GET", path: "/v1/skills/"},
		{name: "GET skills slash met query", method: "GET", path: "/v1/skills/?q=api"},
		{name: "GET skills slash met prefix", method: "GET", path: "/v1/skills/", headers: map[string]string{"X-Forwarded-Prefix": "/skills-register"}},
		{name: "GET skill slash", method: "GET", path: "/v1/skills/s1/"},
		{name: "GET skill.md slash", method: "GET", path: "/v1/skills/s1/skill.md/"},
		{name: "GET sources slash", method: "GET", path: "/v1/sources/"},
		{name: "POST sources slash", method: "POST", path: "/v1/sources/", headers: jsonCT, body: `{}`},
		{name: "DELETE sources slash", method: "DELETE", path: "/v1/sources/"},
		{name: "GET openapi.json slash", method: "GET", path: "/v1/openapi.json/"},
		{name: "HEAD skills slash", method: "HEAD", path: "/v1/skills/"},

		// CORS
		{name: "cors GET", method: "GET", path: "/v1/skills", headers: origin},
		{name: "cors GET same origin", method: "GET", path: "/v1/skills", headers: map[string]string{"Origin": "http://{host}"}},
		{name: "cors 404", method: "GET", path: "/v1/plugins", headers: origin},
		{name: "cors 405", method: "DELETE", path: "/v1/sources", headers: origin},
		{name: "cors 400", method: "GET", path: "/v1/skills?page=abc", headers: origin},
		{name: "cors POST", method: "POST", path: "/v1/organisations", headers: map[string]string{"Origin": "https://developer.overheid.nl", "Content-Type": "application/json"}, body: `{"uri":"` + otherOrg + `"}`},
		{name: "cors skill.md", method: "GET", path: "/v1/skills/s1/skill.md", headers: origin},
		{name: "cors openapi.json", method: "GET", path: "/v1/openapi.json", headers: origin},
		{name: "cors preflight skills", method: "OPTIONS", path: "/v1/skills", headers: preflight},
		{name: "cors preflight sources", method: "OPTIONS", path: "/v1/sources", headers: preflight},
		{name: "cors preflight source", method: "OPTIONS", path: "/v1/sources/{sourceID}", headers: preflight},
		{name: "cors preflight onbekend pad", method: "OPTIONS", path: "/v1/plugins", headers: preflight},
		{name: "cors preflight alleen origin", method: "OPTIONS", path: "/v1/skills", headers: origin},
		{name: "OPTIONS zonder origin", method: "OPTIONS", path: "/v1/skills"},
		{name: "OPTIONS zonder origin onbekend pad", method: "OPTIONS", path: "/v1/plugins"},

		// Fouten in de server
		{name: "panic", method: "GET", path: "/v1/skills", server: "panic"},
		{name: "panic met origin", method: "GET", path: "/v1/sources/x", headers: origin, server: "panic"},
		{name: "panic skill.md", method: "GET", path: "/v1/skills/x/skill.md", server: "panic"},
		{name: "database weg", method: "GET", path: "/v1/skills", server: "dbdown"},
		{name: "database weg skill.md", method: "GET", path: "/v1/skills/s1/skill.md", server: "dbdown"},
		{name: "database weg POST", method: "POST", path: "/v1/organisations", headers: jsonCT, body: `{"uri":"` + otherOrg + `"}`, server: "dbdown"},
	}
}

// TestContract legt per route het zichtbare gedrag van de API vast: status,
// headers en body, ook voor foutgevallen, CORS en routering. De verwachte
// responses staan in testdata/contract.golden.json.
func TestContract(t *testing.T) {
	// De OAS wordt relatief aan de werkmap geserveerd, net als in de container.
	t.Chdir("../..")
	golden := "pkg/skill_client/" + contractGolden

	want := map[string]contractResponse{}
	if !*updateContract {
		raw, err := os.ReadFile(golden)
		require.NoError(t, err)
		require.NoError(t, json.Unmarshal(raw, &want))
	}

	got := map[string]contractResponse{}
	for _, tc := range contractCases() {
		t.Run(tc.name, func(t *testing.T) {
			resp := runContractCase(t, tc)
			got[tc.name] = resp
			if *updateContract {
				return
			}
			exp, ok := want[tc.name]
			require.True(t, ok, "geen vastgelegde response voor %q", tc.name)
			assert.Equal(t, exp, resp)
		})
	}

	if *updateContract {
		raw, err := json.MarshalIndent(got, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(golden, append(raw, '\n'), 0o600))
		return
	}
	assert.Len(t, got, len(want), "vastgelegde cases die niet meer bestaan")
}

func runContractCase(t *testing.T, tc contractCase) contractResponse {
	t.Helper()
	router, sourceID := contractServer(t, tc.server)
	srv := httptest.NewServer(router)
	defer srv.Close()
	host := strings.TrimPrefix(srv.URL, "http://")

	path := strings.ReplaceAll(tc.path, "{sourceID}", sourceID)
	var body io.Reader
	if tc.body != "" {
		body = strings.NewReader(tc.body)
	}
	req, err := http.NewRequestWithContext(context.Background(), tc.method, srv.URL+path, body)
	require.NoError(t, err)
	for k, v := range tc.headers {
		req.Header.Set(k, strings.ReplaceAll(v, "{host}", host))
	}
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	require.NoError(t, err)
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(res.Body)
	require.NoError(t, err)

	normalize := func(s string) string {
		if sourceID != "" {
			s = strings.ReplaceAll(s, sourceID, "<sourceID>")
		}
		s = strings.ReplaceAll(s, host, "<host>")
		s = uuidRe.ReplaceAllString(s, "<uuid>")
		return timeRe.ReplaceAllString(s, "<time>")
	}

	headers := map[string][]string{}
	for k, vs := range res.Header {
		switch k {
		case "Date", "Last-Modified":
			vs = []string{"<time>"}
		case "Content-Length":
			// Varieert met de lengte van tijdstempels; de body zelf wordt
			// wel exact vergeleken.
			vs = []string{"<length>"}
		}
		out := make([]string, len(vs))
		for i, v := range vs {
			out[i] = normalize(v)
		}
		sort.Strings(out)
		headers[k] = out
	}

	b := normalize(string(raw))
	if strings.HasPrefix(path, "/v1/openapi.json") && res.StatusCode == http.StatusOK && len(raw) > 0 {
		sum := sha256.Sum256(raw)
		b = "sha256:" + hex.EncodeToString(sum[:])
	}
	return contractResponse{Status: res.StatusCode, Headers: headers, Body: b}
}

var (
	uuidRe = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)
	timeRe = regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)`)
)

// contractServer bouwt de API met een gevulde database.
func contractServer(t *testing.T, kind string) (http.Handler, string) {
	t.Helper()
	t.Setenv("ENABLE_TYPESENSE", "false")
	if kind == "panic" {
		// Zonder service raakt elke handler een nil pointer.
		return api.NewRouter("0.1.0", handler.NewSkillController(nil)), ""
	}

	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(database.Models...))
	stub := &stubHarvester{result: &harvester.Result{
		Name:        "overheid-plugins",
		Description: "Plugins van de overheid",
		Plugins: []models.Plugin{
			{Id: "p1", Name: "standaarden", DisplayName: "Standaarden", Version: "1.0.0", Author: "Geonovum", RepoUrl: "https://github.com/org/standaarden", Category: "development", Tags: []string{"api"}},
		},
		Skills: []models.Skill{
			{Id: "s1", PluginID: strPtr("p1"), Name: "ls-api", Description: "API Design Rules <&>", Path: "skills/ls-api/SKILL.md", RepoUrl: "https://github.com/org/standaarden", Ref: "abc", Frontmatter: map[string]any{"name": "ls-api", "description": "API Design Rules"}, Content: "---\nname: ls-api\n---\nBody <b>&</b>\n"},
			{Id: "s2", PluginID: strPtr("p1"), Name: "ls-dk", Description: "Digikoppeling", Path: "skills/ls-dk/SKILL.md", RepoUrl: "https://github.com/org/standaarden"},
		},
	}}
	svc := services.NewSkillService(repositories.NewSkillsRepository(db), stub)
	svc.SetOrganisationLabeler(func(context.Context, string) (string, error) { return "Geonovum", nil })
	svc.SetBackgroundRunner(func(f func()) { f() })
	router := api.NewRouter("0.1.0", handler.NewSkillController(svc))

	sourceID := ""
	if kind != "dbdown" {
		sourceID = createSource(t, router, models.SourceTypeMarketplace, "https://github.com/org/market").Id
	} else {
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	}
	return router, sourceID
}
