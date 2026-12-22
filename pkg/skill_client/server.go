package skill_client

import (
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	problem "github.com/developer-overheid-nl/don-skills-register/pkg/skill_client/helpers/problem"
)

// Router is de HTTP-router van de API, op basis van http.ServeMux met
// methode- en padpatronen. Daaromheen zitten logging, CORS, de
// API-Version-header, panic recovery en problem+json voor 404 en 405.
//
// Het gedrag rond routering is gelijk aan dat van de vorige gin-router:
//   - GET-routes beantwoorden geen HEAD (405), behalve de OAS;
//   - een pad met een overbodige slash aan het eind krijgt een redirect
//     (301 voor GET, 307 voor andere methodes), zonder CORS-headers;
//   - een bekend pad met een andere methode geeft 405 met een Allow-header.
type Router struct {
	mux        *http.ServeMux
	apiVersion string
	cors       corsConfig
	logger     *slog.Logger

	// methods in volgorde van eerste registratie; bepaalt de volgorde in
	// de Allow-header.
	methods []string
	// headOK zijn de GET-patronen die ook HEAD beantwoorden.
	headOK map[string]bool
	routes []string
}

func newRouter(apiVersion string, cors corsConfig) *Router {
	return &Router{
		mux:        http.NewServeMux(),
		apiVersion: apiVersion,
		cors:       cors,
		logger:     slog.Default(),
		headOK:     map[string]bool{},
	}
}

func (rt *Router) handle(method, pattern string, h http.Handler) {
	rt.mux.Handle(method+" "+pattern, h)
	rt.routes = append(rt.routes, method+" "+pattern)
	rt.addMethod(method)
}

func (rt *Router) allowHead(pattern string) {
	rt.headOK[http.MethodGet+" "+pattern] = true
	rt.addMethod(http.MethodHead)
}

func (rt *Router) addMethod(method string) {
	if !slices.Contains(rt.methods, method) {
		rt.methods = append(rt.methods, method)
	}
}

// Routes geeft de routes als "METHODE /pad/{param}".
func (rt *Router) Routes() []string {
	return slices.Clone(rt.routes)
}

// match zoekt de route voor method en path. Paden worden niet opgeschoond:
// "/v1//skills" bestaat niet.
func (rt *Router) match(method, p string) (string, bool) {
	if !isCleanPath(p) {
		return "", false
	}
	req := &http.Request{Method: method, URL: &url.URL{Path: p}, Host: "localhost"}
	_, pattern := rt.mux.Handler(req)
	if pattern == "" {
		return "", false
	}
	// http.ServeMux laat GET-patronen ook HEAD afhandelen.
	if method == http.MethodHead && !strings.HasPrefix(pattern, http.MethodHead+" ") && !rt.headOK[pattern] {
		return "", false
	}
	return pattern, true
}

func isCleanPath(p string) bool {
	if p == "" || p[0] != '/' {
		return false
	}
	c := path.Clean(p)
	if strings.HasSuffix(p, "/") && c != "/" {
		c += "/"
	}
	return c == p
}

// allowed geeft de andere methodes waarmee het pad wel bestaat.
func (rt *Router) allowed(method, p string) []string {
	var out []string
	for _, m := range rt.methods {
		if m == method {
			continue
		}
		if _, ok := rt.match(m, p); ok {
			out = append(out, m)
		}
	}
	return out
}

func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	rw := &responseWriter{ResponseWriter: w}
	route := ""
	defer func() { rt.logRequest(r, route, rw, start) }()

	// Routeren op het gedecodeerde pad (zoals gin): een %2F in een id is
	// dan een gewone slash.
	u := *r.URL
	u.RawPath = ""
	req := r.WithContext(r.Context())
	req.URL = &u

	var h http.Handler
	if pattern, ok := rt.match(req.Method, req.URL.Path); ok {
		route = pattern
		h = rt.mux
	} else {
		if target, ok := rt.trailingSlashRedirect(r); ok {
			code := http.StatusMovedPermanently
			if r.Method != http.MethodGet {
				code = http.StatusTemporaryRedirect
			}
			http.Redirect(rw, r, target, code)
			return
		}
		if allowed := rt.allowed(req.Method, req.URL.Path); len(allowed) > 0 {
			w.Header().Set("Allow", strings.Join(allowed, ", "))
			h = rt.problemHandler(problem.New(http.StatusMethodNotAllowed, "Method not allowed"))
		} else {
			h = rt.problemHandler(problem.NewNotFound("Resource does not exist"))
		}
	}

	if rt.cors.apply(rw, req) {
		return // preflight afgehandeld
	}
	rw.apiVersion = rt.apiVersion
	defer rt.recoverPanic(rw, req)
	h.ServeHTTP(rw, req)
}

// trailingSlashRedirect geeft het doel van een redirect als het pad zonder
// slash aan het eind wel bestaat voor deze methode. X-Forwarded-Prefix wordt
// meegenomen, zoals gin dat deed.
func (rt *Router) trailingSlashRedirect(r *http.Request) (string, bool) {
	p := r.URL.Path
	if r.Method == http.MethodConnect || p == "/" || len(p) < 2 || !strings.HasSuffix(p, "/") {
		return "", false
	}
	if !slices.Contains(rt.methods, r.Method) {
		return "", false
	}
	if _, ok := rt.match(r.Method, strings.TrimSuffix(p, "/")); !ok {
		return "", false
	}

	if prefix := path.Clean(r.Header.Get("X-Forwarded-Prefix")); prefix != "." {
		prefix = removeRepeatedSlash(sanitizePathChars(prefix))
		p = prefix + "/" + p
	}
	u := *r.URL
	u.Path = strings.TrimSuffix(p, "/")
	return u.String(), true
}

// sanitizePathChars houdt alleen ASCII-letters, cijfers, '/' en '-' over.
func sanitizePathChars(s string) string {
	return strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '/' || r == '-' {
			return r
		}
		return -1
	}, s)
}

func removeRepeatedSlash(s string) string {
	for strings.Contains(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	return s
}

func (rt *Router) problemHandler(p problem.ProblemJSON) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("API-Version", rt.apiVersion)
		writeProblem(w, p)
	})
}

// recoverPanic vangt een panic in een handler af: 500 zonder body, zoals
// gin.Recovery deed.
func (rt *Router) recoverPanic(w *responseWriter, r *http.Request) {
	rec := recover()
	if rec == nil {
		return
	}
	if rec == http.ErrAbortHandler { //nolint:errorlint // sentinel uit net/http, niet gewrapt
		panic(rec)
	}
	rt.logger.ErrorContext(r.Context(), "panic in handler",
		"component", "http_server",
		"method", r.Method,
		"path", r.URL.Path,
		"panic", fmt.Sprint(rec),
	)
	if !w.wroteHeader {
		w.WriteHeader(http.StatusInternalServerError)
	}
}

// logRequest legt één gestructureerd event per request vast, met dezelfde
// velden als de gin-middleware in don-register-common/logging. De query
// string wordt bewust niet gelogd.
func (rt *Router) logRequest(r *http.Request, route string, w *responseWriter, start time.Time) {
	level := slog.LevelInfo
	if w.status >= http.StatusInternalServerError {
		level = slog.LevelError
	}
	rt.logger.Log(r.Context(), level, "HTTP request completed",
		"component", "http_server",
		"operation", "request",
		"method", r.Method,
		"route", strings.TrimPrefix(route, r.Method+" "),
		"path", r.URL.Path,
		"status_code", w.statusCode(),
		"duration_ms", time.Since(start).Milliseconds(),
		"response_bytes", w.bytes,
	)
}

// responseWriter houdt status en grootte bij en zet de API-Version-header op
// elke response zodra die gezet is.
type responseWriter struct {
	http.ResponseWriter
	apiVersion  string
	status      int
	bytes       int
	wroteHeader bool
}

func (w *responseWriter) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.status = code
	if w.apiVersion != "" {
		w.Header().Set("API-Version", w.apiVersion)
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *responseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	return n, err
}

func (w *responseWriter) statusCode() int {
	if w.status == 0 {
		return http.StatusOK
	}
	return w.status
}

// Unwrap laat http.ResponseController bij de onderliggende writer.
func (w *responseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// corsConfig staat alle origins toe, zoals de gedeelde gin-router in
// don-register-common (gin-contrib/cors met AllowAllOrigins).
type corsConfig struct {
	allowHeaders  []string
	exposeHeaders []string
}

var corsAllowMethods = []string{"GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"}

const corsMaxAge = 12 * time.Hour

// apply zet de CORS-headers. Bij een preflight (OPTIONS met een Origin van
// een ander domein) is het antwoord 204 en geeft apply true terug.
func (c corsConfig) apply(w http.ResponseWriter, r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" || origin == "http://"+r.Host || origin == "https://"+r.Host {
		return false
	}
	h := w.Header()
	if r.Method == http.MethodOptions {
		h.Set("Access-Control-Allow-Methods", strings.Join(corsAllowMethods, ","))
		h.Set("Access-Control-Allow-Headers", canonicalList(c.allowHeaders))
		h.Set("Access-Control-Max-Age", strconv.FormatInt(int64(corsMaxAge/time.Second), 10))
		h.Set("Access-Control-Allow-Origin", "*")
		w.WriteHeader(http.StatusNoContent)
		return true
	}
	h.Set("Access-Control-Expose-Headers", canonicalList(c.exposeHeaders))
	h.Set("Access-Control-Allow-Origin", "*")
	return false
}

func canonicalList(headers []string) string {
	out := make([]string, 0, len(headers))
	for _, v := range headers {
		v = http.CanonicalHeaderKey(strings.ToLower(strings.TrimSpace(v)))
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return strings.Join(out, ",")
}
