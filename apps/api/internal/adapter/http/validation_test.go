package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// Edge cases the API has to answer sensibly. Each one is a shape a real client
// eventually sends — by accident, by a bug, or on purpose.
func TestCalc_EdgeCases(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	tests := map[string]struct {
		body       string
		wantStatus int
		wantDetail string
	}{
		"division by zero":        {`{"expression":"1/0"}`, http.StatusBadRequest, "division by zero"},
		"division by zero group":  {`{"expression":"5/(3-3)"}`, http.StatusBadRequest, "division by zero"},
		"square root of negative": {`{"expression":"√(-4)"}`, http.StatusBadRequest, "square root of a negative"},
		"overflow":                {`{"expression":"9^999"}`, http.StatusBadRequest, "not a finite number"},

		"empty expression":     {`{"expression":""}`, http.StatusBadRequest, "required"},
		"whitespace only":      {`{"expression":"   "}`, http.StatusBadRequest, "required"},
		"missing field":        {`{}`, http.StatusBadRequest, "required"},
		"trailing operator":    {`{"expression":"1+"}`, http.StatusBadRequest, "malformed"},
		"leading operator":     {`{"expression":"*5"}`, http.StatusBadRequest, "malformed"},
		"unbalanced open":      {`{"expression":"(1+2"}`, http.StatusBadRequest, "malformed"},
		"unbalanced close":     {`{"expression":"1+2)"}`, http.StatusBadRequest, "malformed"},
		"letters":              {`{"expression":"2+abc"}`, http.StatusBadRequest, "malformed"},
		"two decimal points":   {`{"expression":"1.2.3"}`, http.StatusBadRequest, "malformed"},
		"emoji":                {`{"expression":"2+🙂"}`, http.StatusBadRequest, "malformed"},
		"null byte":            {"{\"expression\":\"2+\\u0000\"}", http.StatusBadRequest, "malformed"},
		"sql-ish":              {`{"expression":"1; DROP TABLE calculations"}`, http.StatusBadRequest, "malformed"},
		"code-ish":             {`{"expression":"process.exit(1)"}`, http.StatusBadRequest, "malformed"},
		"wrong field type":     {`{"expression":123}`, http.StatusBadRequest, "malformed JSON"},
		"null expression":      {`{"expression":null}`, http.StatusBadRequest, "required"},
		"unknown field":        {`{"expr":"1+1"}`, http.StatusBadRequest, "malformed JSON"},
		"truncated json":       {`{"expression":`, http.StatusBadRequest, "malformed JSON"},
		"empty body":           {``, http.StatusBadRequest, "malformed JSON"},
		"array instead of obj": {`[1,2,3]`, http.StatusBadRequest, "malformed JSON"},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			res, err := srv.Client().Post(srv.URL+"/api/calc", "application/json", strings.NewReader(tc.body))
			if err != nil {
				t.Fatalf("POST: %v", err)
			}
			defer res.Body.Close()

			if res.StatusCode != tc.wantStatus {
				t.Fatalf("status = %d, want %d", res.StatusCode, tc.wantStatus)
			}

			// Every rejection is problem+json, never a bare string or an HTML page.
			if ct := res.Header.Get("Content-Type"); ct != "application/problem+json" {
				t.Errorf("Content-Type = %q, want application/problem+json", ct)
			}

			var body struct {
				Status int    `json:"status"`
				Title  string `json:"title"`
				Detail string `json:"detail"`
			}
			if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
				t.Fatalf("decode problem: %v", err)
			}
			if body.Status != tc.wantStatus {
				t.Errorf("problem.status = %d, want %d", body.Status, tc.wantStatus)
			}
			if !strings.Contains(body.Detail, tc.wantDetail) {
				t.Errorf("detail = %q, want it to mention %q", body.Detail, tc.wantDetail)
			}
		})
	}
}

// An expression longer than the domain allows must be refused by size, not
// parsed and then found wanting — that is the difference between a bounded and
// an unbounded amount of work per request.
func TestCalc_RejectsOversizedExpression(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	body := fmt.Sprintf(`{"expression":%q}`, strings.Repeat("1+", 200)+"1")

	res, err := srv.Client().Post(srv.URL+"/api/calc", "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}

// Deep nesting is the recursive-descent parser's own failure mode: each level
// is a stack frame. The length limit is what bounds it, and this proves the
// bound holds rather than trusting it.
func TestCalc_HandlesDeepNesting(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	depth := 100
	expression := strings.Repeat("(", depth) + "1" + strings.Repeat(")", depth)

	res, err := srv.Client().Post(srv.URL+"/api/calc", "application/json",
		strings.NewReader(fmt.Sprintf(`{"expression":%q}`, expression)))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d, want 201 — deep nesting inside the length limit must still evaluate", res.StatusCode)
	}
}

func TestHistory_RejectsNonNumericLimit(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	res, err := srv.Client().Get(srv.URL + "/api/history?limit=abc")
	if err != nil {
		t.Fatalf("GET: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", res.StatusCode)
	}
}

// A negative or absurd limit is clamped rather than refused: it is a hint about
// page size, not a statement the client can get wrong in a meaningful way.
func TestHistory_ClampsLimit(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	for _, limit := range []string{"-5", "0", "100000"} {
		res, err := srv.Client().Get(srv.URL + "/api/history?limit=" + limit)
		if err != nil {
			t.Fatalf("GET limit=%s: %v", limit, err)
		}
		res.Body.Close()

		if res.StatusCode != http.StatusOK {
			t.Errorf("limit=%s: status = %d, want 200", limit, res.StatusCode)
		}
	}
}

// A field problem must be reported once. It was reported three times: the walk
// used errors.As, which searches the whole tree, so every level above the
// FieldError found it again.
func TestCalc_ReportsEachFieldProblemOnce(t *testing.T) {
	t.Parallel()
	srv := newTestServer(t)

	res, err := srv.Client().Post(srv.URL+"/api/calc", "application/json",
		strings.NewReader(`{"expression":""}`))
	if err != nil {
		t.Fatalf("POST: %v", err)
	}
	defer res.Body.Close()

	var body struct {
		Fields []struct {
			Field   string `json:"field"`
			Message string `json:"message"`
		} `json:"fields"`
	}
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if len(body.Fields) != 1 {
		t.Fatalf("len(fields) = %d, want 1: %+v", len(body.Fields), body.Fields)
	}
	if body.Fields[0].Field != "expression" || body.Fields[0].Message != "required" {
		t.Errorf("fields[0] = %+v, want expression/required", body.Fields[0])
	}
}
