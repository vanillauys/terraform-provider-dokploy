package client

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateEnvironmentSendsDescriptionAsPlainString(t *testing.T) {
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/environment.create" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &body)
		_, _ = w.Write([]byte(`{"environmentId":"e1","name":"qa","projectId":"p1","description":"","env":"","isDefault":false}`))
	}))
	defer srv.Close()

	c, err := New(srv.URL, "k", false, "test")
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.CreateEnvironment(context.Background(), CreateEnvironmentRequest{
		Name: "qa", ProjectID: "p1", Description: "",
	})
	if err != nil {
		t.Fatal(err)
	}
	// Dialect C: the key must be present and must be a string, never null and
	// never absent. An absent key silently keeps the old value; a null 400s.
	v, ok := body["description"]
	if !ok {
		t.Fatal("description key absent from request body; dialect C requires it to be sent")
	}
	if _, isString := v.(string); !isString {
		t.Fatalf("description sent as %T (%v); dialect C requires a string", v, v)
	}
	if got.EnvironmentID != "e1" {
		t.Errorf("EnvironmentID = %q, want e1", got.EnvironmentID)
	}
}

func TestGetEnvironmentDecodesNullDescriptionAsEmptyString(t *testing.T) {
	// environment.one returns null for a never-set description, and omits
	// createdAt entirely — both verified live.
	srv := testRoutes(t, route{
		Method: http.MethodGet, Path: "/api/environment.one", Status: http.StatusOK,
		Body: `{"environmentId":"e1","name":"qa","projectId":"p1","description":null,"env":"","isDefault":true}`,
	})
	defer srv.Close()

	c, _ := New(srv.URL, "k", false, "test")
	got, err := c.GetEnvironment(context.Background(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Description != "" {
		t.Errorf("Description = %q, want \"\" (JSON null must decode to the zero value)", got.Description)
	}
	if !got.IsDefault {
		t.Error("IsDefault = false, want true")
	}
}

func TestEnvironmentServicesExtractsNameAndID(t *testing.T) {
	// environment.one embeds each service collection.
	srv := testRoutes(t, route{
		Method: http.MethodGet, Path: "/api/environment.one", Status: http.StatusOK,
		Body: `{
			"environmentId":"e1","name":"production","projectId":"p1",
			"description":null,"env":"","isDefault":true,
			"applications":[{"applicationId":"a1","name":"frontend"},
			                {"applicationId":"a2","name":"api"}],
			"compose":[{"composeId":"co1","name":"stack"}],
			"postgres":[{"postgresId":"pg1","name":"db"}],
			"mysql":[{"mysqlId":"my1","name":"mydb"}],
			"redis":[{"redisId":"rd1","name":"cache"}],
			"mariadb":[{"mariadbId":"md1","name":"mariadata"}],
			"mongo":[{"mongoId":"mo1","name":"documentdata"}]
		}`,
	})
	defer srv.Close()

	c, _ := New(srv.URL, "k", false, "test")
	got, err := c.EnvironmentServices(context.Background(), "e1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Applications) != 2 {
		t.Fatalf("got %d applications, want 2", len(got.Applications))
	}
	if got.Applications[0].ID != "a1" || got.Applications[0].Name != "frontend" {
		t.Errorf("applications[0] = %+v, want {a1 frontend}", got.Applications[0])
	}
	if len(got.Compose) != 1 || got.Compose[0].ID != "co1" || got.Compose[0].Name != "stack" {
		t.Errorf("compose = %+v, want one entry {co1 stack}", got.Compose)
	}
	if len(got.Postgres) != 1 || got.Postgres[0].ID != "pg1" {
		t.Errorf("postgres = %+v, want one entry with id pg1", got.Postgres)
	}
	if len(got.Mysql) != 1 || got.Mysql[0].ID != "my1" || got.Mysql[0].Name != "mydb" {
		t.Errorf("mysql = %+v, want one entry {my1 mydb}", got.Mysql)
	}
	if len(got.Redis) != 1 || got.Redis[0].ID != "rd1" || got.Redis[0].Name != "cache" {
		t.Errorf("redis = %+v, want one entry {rd1 cache}", got.Redis)
	}
	if len(got.Mariadb) != 1 || got.Mariadb[0].ID != "md1" || got.Mariadb[0].Name != "mariadata" {
		t.Errorf("mariadb = %+v, want one entry {md1 mariadata}", got.Mariadb)
	}
	if len(got.Mongo) != 1 || got.Mongo[0].ID != "mo1" || got.Mongo[0].Name != "documentdata" {
		t.Errorf("mongo = %+v, want one entry {mo1 documentdata}", got.Mongo)
	}
}

// Dokploy allows two services of the same kind in one environment to share a
// name, so a name lookup must refuse an ambiguous match rather than silently
// taking the first.
func TestFindServiceByName(t *testing.T) {
	refs := []ServiceRef{
		{ID: "a1", Name: "frontend"},
		{ID: "a2", Name: "shared"},
		{ID: "a3", Name: "shared"},
	}

	got, err := FindServiceByName(refs, "frontend", "application")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != "a1" {
		t.Errorf("id = %q, want a1", got)
	}

	if _, err := FindServiceByName(refs, "shared", "application"); err == nil {
		t.Error("two applications named shared must be an error, not a silent pick")
	} else if !strings.Contains(err.Error(), "multiple") {
		t.Errorf("error %q should mention multiple matches", err)
	}

	if _, err := FindServiceByName(refs, "absent", "application"); err == nil {
		t.Error("no match must be an error")
	}

	// Synthetic fixture, not an observed server behavior: this is a
	// defensive case proving the sentinel's own logic, not a claim that
	// Dokploy actually hands out empty service IDs. A string sentinel
	// compared against "" cannot tell "not found yet" apart from "found,
	// and its ID is empty" — this ref set forces exactly that collision so
	// a second same-named ref cannot silently win unchallenged.
	emptyIDDup := []ServiceRef{
		{ID: "", Name: "dup"},
		{ID: "b2", Name: "dup"},
	}
	if _, err := FindServiceByName(emptyIDDup, "dup", "application"); err == nil {
		t.Error("two applications named dup must be an error even when the first match has an empty id")
	} else if !strings.Contains(err.Error(), "multiple") {
		t.Errorf("error %q should mention multiple matches", err)
	}
}

func TestListEnvironmentsBackfillsProjectID(t *testing.T) {
	// environment.byProjectId omits BOTH projectId and env from every row
	// (verified live) — unlike environment.one, which returns them.
	srv := testRoutes(t, route{
		Method: http.MethodGet, Path: "/api/environment.byProjectId", Status: http.StatusOK,
		Body: `[{"environmentId":"e1","name":"production","description":null,"isDefault":true}]`,
	})
	defer srv.Close()

	c, _ := New(srv.URL, "k", false, "test")
	got, err := c.ListEnvironments(context.Background(), "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d environments, want 1", len(got))
	}
	if got[0].ProjectID != "p1" {
		t.Errorf("ProjectID = %q, want p1 (must be backfilled from the argument)", got[0].ProjectID)
	}
}

func TestEnvironmentServicesDecodesLibsql(t *testing.T) {
	srv := testRoutes(t, route{
		Method: http.MethodGet,
		Path:   "/api/environment.one",
		Status: http.StatusOK,
		Body: `{"environmentId":"env-1","libsql":[{"libsqlId":"lib-1","name":"edge"},
		                  {"libsqlId":"lib-2","name":"other"}]}`,
	})
	defer srv.Close()

	c, err := New(srv.URL, "k", false, "test")
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	es, err := c.EnvironmentServices(context.Background(), "env-1")
	if err != nil {
		t.Fatalf("EnvironmentServices: %v", err)
	}
	if len(es.Libsql) != 2 {
		t.Fatalf("Libsql len = %d, want 2", len(es.Libsql))
	}
	if es.Libsql[0].ID != "lib-1" || es.Libsql[0].Name != "edge" {
		t.Errorf("Libsql[0] = %+v, want {lib-1 edge}", es.Libsql[0])
	}
}

// MoveService posts {<router>Id, targetEnvironmentId} to <router>.move.
func TestMoveService(t *testing.T) {
	var body string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/postgres.move" {
			t.Errorf("request = %s %s, want POST /api/postgres.move", r.Method, r.URL.Path)
		}
		b, _ := io.ReadAll(r.Body)
		body = string(b)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	if err := testClient(t, srv).MoveService(context.Background(), "postgres", "pg1", "env2"); err != nil {
		t.Fatalf("MoveService: %v", err)
	}
	if body != `{"postgresId":"pg1","targetEnvironmentId":"env2"}` {
		t.Errorf("body = %s", body)
	}
}

// ChangeDatabasePassword posts the engine id and the password to
// <router>.changePassword, and names the root user only when asked.
func TestChangeDatabasePassword(t *testing.T) {
	for _, tc := range []struct {
		name, router string
		root         bool
		status       int
		reply, body  string
		want         error
	}{
		{name: "user", router: "postgres", status: 200, reply: `true`, body: `{"password":"new","postgresId":"db1"}`},
		{name: "root", router: "mysql", root: true, status: 200, reply: `true`, body: `{"mysqlId":"db1","password":"new","type":"root"}`},
		{name: "not running", router: "mongo", status: 400, reply: `{"message":"No running container found for app-1","code":"BAD_REQUEST"}`, body: `{"mongoId":"db1","password":"new"}`, want: ErrNoRunningContainer},
		{name: "mysql starts", router: "mysql", status: 500, reply: `{"message":"Command execution failed: ERROR 2002 (HY000): Can't connect to local MySQL server through socket '/var/run/mysqld/mysqld.sock' (2)"}`, body: `{"mysqlId":"db1","password":"new"}`, want: ErrDatabaseNotReady},
		{name: "mongo starts", router: "mongo", status: 500, reply: `{"message":"Command execution failed: MongoNetworkError: connect ECONNREFUSED 127.0.0.1:27017"}`, body: `{"mongoId":"db1","password":"new"}`, want: ErrDatabaseNotReady},
		{name: "postgres has no socket", router: "postgres", status: 500, reply: `{"message":"Command execution failed: psql: error: connection to server on socket \"/run/postgresql/.s.PGSQL.5432\" failed: No such file or directory\n\tIs the server running locally and accepting connections on that socket?"}`, body: `{"password":"new","postgresId":"db1"}`, want: ErrDatabaseNotReady},
		{name: "postgres starts", router: "postgres", status: 500, reply: `{"message":"Command execution failed: psql: error: connection to server on socket \"/run/postgresql/.s.PGSQL.5432\" failed: FATAL:  the database system is starting up"}`, body: `{"password":"new","postgresId":"db1"}`, want: ErrDatabaseNotReady},
		{name: "container stopped", router: "mariadb", status: 500, reply: `{"message":"Command execution failed: Error response from daemon: container 6de2 is not running"}`, body: `{"mariadbId":"db1","password":"new"}`, want: ErrDatabaseNotReady},
		{name: "container removed", router: "mariadb", status: 500, reply: `{"message":"Command execution failed: Error response from daemon: No such container: 6de2"}`, body: `{"mariadbId":"db1","password":"new"}`, want: ErrDatabaseNotReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var body string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodPost || r.URL.Path != "/api/"+tc.router+".changePassword" {
					t.Errorf("request = %s %s, want POST /api/%s.changePassword", r.Method, r.URL.Path, tc.router)
				}
				b, _ := io.ReadAll(r.Body)
				body = string(b)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.reply))
			}))
			defer srv.Close()
			err := testClient(t, srv).ChangeDatabasePassword(context.Background(), tc.router, "db1", "new", tc.root)
			if !errors.Is(err, tc.want) {
				t.Errorf("error = %v, want %v", err, tc.want)
			}
			if body != tc.body {
				t.Errorf("body = %s, want %s", body, tc.body)
			}
		})
	}
}

// TestChangeDatabasePasswordDenied pins that a wrong stored password is not
// ErrDatabaseNotReady: a new try cannot repair it.
func TestChangeDatabasePasswordDenied(t *testing.T) {
	for router, message := range map[string]string{
		"mysql":    `ERROR 1045 (28000): Access denied for user 'root'@'localhost' (using password: YES)`,
		"mongo":    `MongoServerError: Authentication failed.`,
		"postgres": `psql: error: connection to server on socket "/run/postgresql/.s.PGSQL.5432" failed: FATAL:  password authentication failed for user "acc"`,
	} {
		t.Run(router, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusInternalServerError)
				_ = json.NewEncoder(w).Encode(map[string]string{"message": "Command execution failed: " + message})
			}))
			defer srv.Close()
			err := testClient(t, srv).ChangeDatabasePassword(context.Background(), router, "db1", "new", false)
			if err == nil || errors.Is(err, ErrDatabaseNotReady) || errors.Is(err, ErrNoRunningContainer) {
				t.Errorf("error = %v, want an error that is not one of the two sentinels", err)
			}
		})
	}
}
