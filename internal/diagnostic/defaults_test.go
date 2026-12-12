package diagnostic

import "testing"

func TestDefaultMessageKnownCodes(t *testing.T) {
	cases := []struct {
		code string
		want string
	}{
		{CodeSQLIncomplete, "incomplete SQL"},
		{CodeSQLVar, "variable parse error"},
		{CodeTemplateParse, "template parse error"},
		{CodeSQLBuild, "build SQL error"},
	}
	for _, c := range cases {
		if got := DefaultMessage(c.code); got != c.want {
			t.Fatalf("code=%s got=%q want=%q", c.code, got, c.want)
		}
		if got := DefaultHint(c.code); got == "" {
			t.Fatalf("code=%s expected non-empty hint", c.code)
		}
	}
}

func TestNew_FillsDefaultsWhenEmpty(t *testing.T) {
	e := New(CodeSQLIncomplete, "")
	if e.Diag.Message == "" || e.Diag.Message != DefaultMessage(CodeSQLIncomplete) {
		t.Fatalf("unexpected message: %q", e.Diag.Message)
	}
	if e.Diag.Hint == "" {
		t.Fatalf("expected hint")
	}
}

func TestWrap_FillsDefaultsWhenEmpty(t *testing.T) {
	e := Wrap(assertErr{}, CodeSQLBuild, "")
	if e.Diag.Message == "" || e.Diag.Message != DefaultMessage(CodeSQLBuild) {
		t.Fatalf("unexpected message: %q", e.Diag.Message)
	}
	if e.Diag.Hint == "" {
		t.Fatalf("expected hint")
	}
}

func TestWrap_PreservesDiagnostic(t *testing.T) {
	original := Diagnostic{
		Code: CodeSQLVar, Message: "unknown variable @id", Hint: "Check the id parameter",
		File: "query.go", Line: 12, Interface: "Query", Method: "FindByID",
	}
	err := &Error{Diag: original, Err: assertErr{}}
	first := WrapCode(err, CodeSQLBuild)
	second := Wrap(err, CodeTemplateParse, "invalid template")

	for _, tc := range []struct {
		name    string
		got     *Error
		code    string
		message string
	}{
		{"original", err, original.Code, original.Message},
		{"WrapCode", first, CodeSQLBuild, original.Message},
		{"Wrap", second, CodeTemplateParse, "invalid template"},
	} {
		want := original
		want.Code, want.Message = tc.code, tc.message
		if tc.got.Diag != want {
			t.Errorf("%s: got %+v, want %+v", tc.name, tc.got.Diag, want)
		}
		if tc.got.Unwrap() != (assertErr{}) {
			t.Errorf("%s: lost original cause", tc.name)
		}
	}
}

func TestWrap_FillsMissingDetailsFromExistingCode(t *testing.T) {
	err := &Error{Diag: Diagnostic{Code: CodeSQLVar}}
	got := Wrap(err, "", "")
	if got.Diag.Message != DefaultMessage(CodeSQLVar) || got.Diag.Hint != DefaultHint(CodeSQLVar) {
		t.Errorf("unexpected defaults: %+v", got.Diag)
	}
}

type assertErr struct{}

func (assertErr) Error() string { return "x" }
