package skill_client_test

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/pb33f/libopenapi"
	validator "github.com/pb33f/libopenapi-validator"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// knownRequestDeviations zijn requests waarbij de server en api/openapi.json
// het (nog) oneens zijn over geldigheid. Het gedrag is bewust gelijk
// gehouden aan de gin-implementatie; rechttrekken is een vervolgstap.
var knownRequestDeviations = map[string]string{
	// Server is soepeler dan de OAS.
	"skills filters en zoekterm":          "niet-ge-encode URI in ?organisation (reserved characters)",
	"filters met selectie":                "niet-ge-encode URI in ?organisation (reserved characters)",
	"skills komma wordt niet gesplitst":   "komma in een explode-parameter",
	"skills perPage 0 is default":         "0 betekent 'niet opgegeven'; OAS zegt minimum 1",
	"skills page 0 is default":            "0 betekent 'niet opgegeven'; OAS zegt minimum 1",
	"skills lege page":                    "lege waarde betekent 'niet opgegeven'",
	"source aanmaken zonder content-type": "body wordt altijd als JSON gelezen",
	"organisatie aanmaken":                "OAS verwijst naar OrganisationSummary (label verplicht); de server haalt het label uit TOOI",
	"organisatie dubbel":                  "idem",
	"organisatie lege body":               "lege body wordt niet gevalideerd",
	// Server is strenger dan de OAS.
	"skills page dubbel":     "herhaalde scalaire parameter",
	"skills q dubbel":        "herhaalde scalaire parameter",
	"filters q dubbel":       "herhaalde scalaire parameter",
	"source url geen url":    "format: uri wordt door de validator niet afgedwongen",
	"source url zonder host": "idem",
	"source gitlab":          "alleen github.com wordt ondersteund",
	"source body te groot":   "maximaal 256 KiB",
}

// TestRequestsMatchOpenAPI controleert per contractcase dat de OAS en de
// server het eens zijn: een request dat volgens api/openapi.json geldig is,
// krijgt geen 400, en een ongeldig request wel.
func TestRequestsMatchOpenAPI(t *testing.T) {
	spec, err := os.ReadFile("../../api/openapi.json")
	require.NoError(t, err)
	doc, err := libopenapi.NewDocument(spec)
	require.NoError(t, err)
	v, errs := validator.NewValidator(doc)
	require.Empty(t, errs)

	raw, err := os.ReadFile(contractGolden)
	require.NoError(t, err)
	var golden map[string]contractResponse
	require.NoError(t, json.Unmarshal(raw, &golden))

	seen := map[string]bool{}
	for _, tc := range contractCases() {
		status := golden[tc.name].Status
		// Alleen requests die een handler bereiken.
		if tc.server != "" || tc.method == http.MethodOptions || tc.headers["Origin"] != "" ||
			(status != http.StatusOK && status != http.StatusCreated && status != http.StatusBadRequest && status != http.StatusConflict) {
			continue
		}
		t.Run(tc.name, func(t *testing.T) {
			path := strings.ReplaceAll(tc.path, "{sourceID}", "6f1c1d3e-0000-4000-8000-000000000000")
			req, err := http.NewRequestWithContext(context.Background(), tc.method, "https://api.developer.overheid.nl/skills-register"+path, strings.NewReader(tc.body))
			require.NoError(t, err)
			for k, h := range tc.headers {
				req.Header.Set(k, h)
			}
			validByOAS, _ := v.ValidateHttpRequest(req)
			acceptedByServer := status != http.StatusBadRequest

			if reason, known := knownRequestDeviations[tc.name]; known {
				seen[tc.name] = true
				assert.NotEqual(t, validByOAS, acceptedByServer, "afwijking is opgelost (%s): haal hem uit knownRequestDeviations", reason)
				return
			}
			assert.Equal(t, validByOAS, acceptedByServer, "OAS geldig=%v, server status=%d", validByOAS, status)
		})
	}
	for name := range knownRequestDeviations {
		assert.True(t, seen[name], "onbekende case in knownRequestDeviations: %s", name)
	}
}
