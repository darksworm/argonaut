package appdelete

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/darksworm/argonaut/pkg/api"
	"github.com/darksworm/argonaut/pkg/model"
)

// p14API records every delete request the service sends.
type p14API struct {
	calls []api.DeleteRequest
	ctxs  []context.Context
	err   error
}

func (a *p14API) DeleteApplication(ctx context.Context, req api.DeleteRequest) error {
	a.ctxs = append(a.ctxs, ctx)
	a.calls = append(a.calls, req)
	return a.err
}

type p14CtxKey struct{}

func p14Str(s string) *string { return &s }

func TestChar_P14_DeleteApplicationSendsRequest(t *testing.T) {
	fake := &p14API{}
	svc := NewAppDeleteServiceWithAPI(fake)
	ctx := context.WithValue(context.Background(), p14CtxKey{}, "marker")
	ns := p14Str("team-a")
	req := AppDeleteRequest{AppName: "web", AppNamespace: ns, Cascade: false, PropagationPolicy: "orphan", Force: true}

	resp, err := svc.DeleteApplication(ctx, nil, req)

	if err != nil || !reflect.DeepEqual(resp, &AppDeleteResponse{Success: true}) {
		t.Fatalf("resp = %+v, err = %v", resp, err)
	}
	want := []api.DeleteRequest{{AppName: "web", AppNamespace: ns, Cascade: false, PropagationPolicy: "orphan"}}
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %+v, want %+v", fake.calls, want)
	}
	if fake.calls[0].AppNamespace != ns {
		t.Fatalf("namespace pointer was copied, want the caller's pointer")
	}
	if fake.ctxs[0].Value(p14CtxKey{}) != "marker" {
		t.Fatalf("context not passed through")
	}
}

func TestChar_P14_DeleteApplicationSameNameApps(t *testing.T) {
	fake := &p14API{}
	svc := NewAppDeleteServiceWithAPI(fake)
	for _, ns := range []string{"team-a", "team-b"} {
		req := AppDeleteRequest{AppName: "web", AppNamespace: p14Str(ns), Cascade: true, PropagationPolicy: "foreground"}
		if _, err := svc.DeleteApplication(context.Background(), &model.Server{}, req); err != nil {
			t.Fatalf("ns %s: %v", ns, err)
		}
	}
	if len(fake.calls) != 2 || *fake.calls[0].AppNamespace != "team-a" || *fake.calls[1].AppNamespace != "team-b" {
		t.Fatalf("calls = %+v", fake.calls)
	}
	if !fake.calls[0].Cascade || fake.calls[1].PropagationPolicy != "foreground" {
		t.Fatalf("cascade or policy lost: %+v", fake.calls)
	}
}

func TestChar_P14_DeleteApplicationInvalidStopsBeforeAPI(t *testing.T) {
	for _, tc := range []struct {
		req  AppDeleteRequest
		want string
	}{
		{AppDeleteRequest{AppName: "", PropagationPolicy: "bogus"}, "application name is required"},
		{AppDeleteRequest{AppName: "web", PropagationPolicy: "Foreground"}, "invalid propagation policy"},
	} {
		fake := &p14API{}
		resp, err := NewAppDeleteServiceWithAPI(fake).DeleteApplication(context.Background(), nil, tc.req)
		if resp != nil || err == nil || err.Error() != tc.want {
			t.Fatalf("%+v: resp = %+v, err = %v, want %q", tc.req, resp, err, tc.want)
		}
		if len(fake.calls) != 0 {
			t.Fatalf("%+v: API called %d times", tc.req, len(fake.calls))
		}
	}
}

func TestChar_P14_DeleteApplicationAPIErrorInResponse(t *testing.T) {
	fake := &p14API{err: errors.New("rpc error: 409 Conflict")}
	resp, err := NewAppDeleteServiceWithAPI(fake).DeleteApplication(context.Background(), nil, AppDeleteRequest{AppName: "web"})
	want := &AppDeleteResponse{Success: false, Error: &AppDeleteError{
		Code: "CONFLICT", Message: "Application has finalizers or cannot be deleted", Retryable: true, StatusCode: 409,
	}}
	if err != nil || !reflect.DeepEqual(resp, want) {
		t.Fatalf("resp = %+v (%+v), err = %v", resp, resp.Error, err)
	}
	if len(fake.calls) != 1 {
		t.Fatalf("API called %d times", len(fake.calls))
	}
}

var p14ValidateCases = []struct {
	req  AppDeleteRequest
	want string
}{
	{AppDeleteRequest{AppName: "web"}, ""},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: "foreground"}, ""},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: "background"}, ""},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: "orphan"}, ""},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: "Orphan"}, "invalid propagation policy"},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: " orphan"}, "invalid propagation policy"},
	{AppDeleteRequest{AppName: "web", PropagationPolicy: "delete"}, "invalid propagation policy"},
	{AppDeleteRequest{AppName: "", PropagationPolicy: "bogus"}, "application name is required"},
	{AppDeleteRequest{AppName: ""}, "application name is required"},
	{AppDeleteRequest{AppName: " ", Force: true}, ""},
}

func TestChar_P14_ValidateDeleteRequest(t *testing.T) {
	svc := NewAppDeleteServiceWithAPI(&p14API{})
	for _, tc := range p14ValidateCases {
		err := svc.ValidateDeleteRequest(tc.req)
		got := ""
		if err != nil {
			got = err.Error()
		}
		if got != tc.want {
			t.Errorf("%+v: err = %q, want %q", tc.req, got, tc.want)
		}
	}
}

type p14ErrCase struct {
	in   string
	want AppDeleteError
}

func p14Unknown(msg string, code int) AppDeleteError {
	return AppDeleteError{Code: "UNKNOWN", Message: msg, Retryable: true, StatusCode: code}
}

var (
	p14NotFound  = AppDeleteError{Code: "NOT_FOUND", Message: "Application no longer exists", Retryable: false, StatusCode: 404}
	p14Forbidden = AppDeleteError{Code: "FORBIDDEN", Message: "Permission denied to delete application", Retryable: false, StatusCode: 403}
	p14Conflict  = AppDeleteError{Code: "CONFLICT", Message: "Application has finalizers or cannot be deleted", Retryable: true, StatusCode: 409}
	p14Server    = AppDeleteError{Code: "SERVER_ERROR", Message: "Server error occurred during deletion", Retryable: true, StatusCode: 500}
)

var p14ErrCases = []p14ErrCase{
	{"404", p14NotFound},
	{"port 14045 refused", p14NotFound},
	{"403 404", p14NotFound},
	{"500 Internal Server Error 404", p14NotFound},
	{"403", p14Forbidden},
	{"Forbidden", p14Forbidden},
	{"409 Forbidden", p14Forbidden},
	{"forbidden", p14Unknown("forbidden", 0)},
	{"409", p14Conflict},
	{"Conflict", p14Conflict},
	{"500 Conflict", p14Conflict},
	{"conflict", p14Unknown("conflict", 0)},
	{"500", p14Server},
	{"Internal Server Error", p14Server},
	{"took 5001ms", p14Server},
	{"internal server error", p14Unknown("internal server error", 0)},
	{"status 502 Bad Gateway", p14Unknown("status 502 Bad Gateway", 502)},
	{"401 then 418", p14Unknown("401 then 418", 401)},
	{"abc 7 410", p14Unknown("abc 7 410", 410)},
	{"399 low", p14Unknown("399 low", 0)},
	{"400 low", p14Unknown("400 low", 400)},
	{"599 high", p14Unknown("599 high", 599)},
	{"600 high", p14Unknown("600 high", 0)},
	{"code 502: bad", p14Unknown("code 502: bad", 0)},
	{"code +418", p14Unknown("code +418", 418)},
	{"status\t503", p14Unknown("status\t503", 503)},
	{"status  504", p14Unknown("status  504", 504)},
	{"", p14Unknown("", 0)},
	{"Not Found", p14Unknown("Not Found", 0)},
}

func TestChar_P14_HandleAPIError(t *testing.T) {
	svc := NewAppDeleteServiceWithAPI(&p14API{}).(*appDeleteServiceImpl)
	for _, tc := range p14ErrCases {
		got := svc.handleAPIError(errors.New(tc.in))
		if got == nil || *got != tc.want {
			t.Errorf("%q: got %+v, want %+v", tc.in, got, tc.want)
		}
	}
}

func TestChar_P14_HandleAPIErrorWrapped(t *testing.T) {
	svc := NewAppDeleteServiceWithAPI(&p14API{}).(*appDeleteServiceImpl)
	err := fmt.Errorf("delete web: %w", errors.New("gone 451"))
	got := svc.handleAPIError(err)
	if *got != p14Unknown("delete web: gone 451", 451) {
		t.Fatalf("got %+v", got)
	}
	a, b := svc.handleAPIError(errors.New("404")), svc.handleAPIError(errors.New("404"))
	if a == b {
		t.Fatalf("handleAPIError returned a shared pointer")
	}
}
