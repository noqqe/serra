package serra

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// c2Get renders indexPage for the given query string. Templates are loaded
// relative to the working directory, so the request runs from the repo root.
func c2Get(t *testing.T, query string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	captureOutput(t, func() { indexPage(rec, httptest.NewRequest(http.MethodGet, "/"+query, nil)) })
	return rec
}

func c2SeedWeb(t *testing.T, client StorageClient) {
	t.Helper()
	bolt := testCard("lea", "161")
	bolt.Name, bolt.SetName, bolt.ReleasedAt = "Lightning Bolt", "Limited Edition Alpha", "1993-08-05"
	bolt.Prices.Usd = 5
	angel := testCard("usg", "1")
	angel.Name, angel.SetName, angel.ReleasedAt = "Serra Angel", "Urza's Saga", "1998-10-12"
	angel.Prices.Usd = 0.5
	c2Own(t, client, bolt, FinishNonfoil, "en", "nm", 2)
	c2Own(t, client, angel, FinishFoil, "en", "nm", 1)
}

func TestIndexPage(t *testing.T) {
	client := testDB(t)
	t.Chdir("../..")
	c2SeedWeb(t, client)

	rec := c2Get(t, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("content type = %q", ct)
	}
	body := rec.Body.String()
	for _, want := range []string{"Lightning Bolt", "Serra Angel", "<strong>2</strong> cards", "Limited Edition Alpha (2)", "Urza&#39;s Saga (1)"} {
		if !strings.Contains(body, want) {
			t.Errorf("body missing %q", want)
		}
	}
}

func TestIndexPageFilters(t *testing.T) {
	client := testDB(t)
	t.Chdir("../..")
	c2SeedWeb(t, client)

	tests := []struct {
		query        string
		want, reject []string
	}{
		{"?set=usg", []string{"Serra Angel", "<strong>1</strong> cards"}, []string{"Lightning Bolt</a>"}},
		{"?name=BOLT", []string{"Lightning Bolt</a>"}, []string{"Serra Angel</a>"}},
		// The name search is literal, so regex syntax neither errors nor matches.
		{"?name=" + "%28.%2A", []string{"<strong>0</strong> cards"}, []string{"Lightning Bolt</a>"}},
		{"?limit=1", []string{"Lightning Bolt</a>"}, []string{"Serra Angel</a>"}},
		{"?limit=1&page=1", []string{"Serra Angel</a>"}, []string{"Lightning Bolt</a>"}},
		{"?sort=value&limit=1", []string{"Serra Angel</a>"}, []string{"Lightning Bolt</a>"}},
		{"?page=5", []string{"<strong>2</strong> cards"}, []string{"Lightning Bolt</a>"}},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			rec := c2Get(t, tt.query)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d", rec.Code)
			}
			body := rec.Body.String()
			for _, w := range tt.want {
				if !strings.Contains(body, w) {
					t.Errorf("body missing %q", w)
				}
			}
			for _, r := range tt.reject {
				if strings.Contains(body, r) {
					t.Errorf("body unexpectedly contains %q", r)
				}
			}
		})
	}
}

func TestIndexPageBadParameters(t *testing.T) {
	testDB(t)
	t.Chdir("../..")
	for _, q := range []string{
		"?page=abc",
		"?page=-1",
		"?limit=abc",
		"?limit=-5",
		fmt.Sprintf("?page=%d", int64(1)<<62), // page*limit would overflow
	} {
		t.Run(q, func(t *testing.T) {
			if rec := c2Get(t, q); rec.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400", rec.Code)
			}
		})
	}
}

func TestIndexPageLimitIsCapped(t *testing.T) {
	testDB(t)
	t.Chdir("../..")
	rec := c2Get(t, "?limit=999999")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), fmt.Sprintf(`name="limit" value="%d"`, maxPageLimit)) {
		t.Error("limit not capped at maxPageLimit")
	}
}

func TestIndexPageMissingTemplates(t *testing.T) {
	testDB(t)
	t.Chdir(t.TempDir())
	rec := c2Get(t, "")
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
}

// The count column shows copies of every finish, including etched.
func TestIndexPageCountIncludesEtched(t *testing.T) {
	client := testDB(t)
	t.Chdir("../..")
	c2Own(t, client, testCard("cmr", "1"), FinishNonfoil, "en", "nm", 1)
	c2Own(t, client, testCard("cmr", "1"), FinishEtched, "en", "nm", 2)

	body := c2Get(t, "").Body.String()
	if !strings.Contains(body, `<span class="count">3</span>`) {
		t.Errorf("body does not show a count of 3 for 1 nonfoil + 2 etched:\n%s", body)
	}
}
