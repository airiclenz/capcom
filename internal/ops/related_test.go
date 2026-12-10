package ops

import (
	"errors"
	"strings"
	"testing"

	"github.com/airiclenz/capcom/internal/config"
	"github.com/airiclenz/capcom/internal/nodestore"
	"github.com/airiclenz/capcom/internal/reflist"
	"github.com/airiclenz/capcom/internal/tree"
)

// relatedIssueText returns the content of a valid open issue file with title, related to the
// issues related names.
func relatedIssueText(title string, related string) string {
	return "---\ntitle: " + title + "\nstatus: open\ntype: task\npriority: 2\nrelated: [" + related + "]\n" +
		"created: 2026-10-11T09:00:00Z\n---\nBody.\n"
}

func TestAddRelated_ThroughAlias_WritesTheCanonicalIDOnTheFirstIssueOnly(t *testing.T) {
	o, s := newOps(t, config.Default(), map[string]string{
		"db-schema":  schemaWithAlias,
		"login-flow": issueText("Build the login", "open"),
	})

	written, err := o.AddRelated("login", "", "schema-v1")

	if err != nil {
		t.Fatalf("AddRelated: %v", err)
	}
	after := readIssue(t, s, "login-flow")
	if !strings.Contains(after, "\nrelated: [db-schema]\n") || written.ID != "login-flow" || written.ETag == "" {
		t.Errorf("written = %+v, file:\n%s", written, after)
	}
	if other := readIssue(t, s, "db-schema"); other != schemaWithAlias {
		t.Errorf("other issue changed:\n%s", other)
	}
}

func TestAddRelated_AlreadyLinkedEitherWay_LeavesTheFileUnchanged(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
	}{
		{name: "on the first", files: map[string]string{
			"db-schema":  schemaWithAlias,
			"login-flow": relatedIssueText("Build the login", "schema-v1"),
		}},
		{name: "on the other", files: map[string]string{
			"db-schema":  relatedIssueText("Design the schema", "login-flow"),
			"login-flow": issueText("Build the login", "open"),
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o, s := newOps(t, config.Default(), test.files)

			written, err := o.AddRelated("login-flow", "", "db-schema")

			if err != nil {
				t.Fatalf("AddRelated: %v", err)
			}
			if after := readIssue(t, s, "login-flow"); after != test.files["login-flow"] || written.ETag == "" {
				t.Errorf("written = %+v, file changed:\n%s", written, after)
			}
		})
	}
}

func TestAddRelated_Self_IsARefusalBesideTheLocatedIssue(t *testing.T) {
	before := issueText("Build the login", "open")
	o, s := newOps(t, config.Default(), map[string]string{"login-flow": before})

	written, err := o.AddRelated("login-flow", "", "login-flow")

	var refusal *reflist.Refusal
	if !errors.As(err, &refusal) || refusal.Reason != reflist.ReasonSelf {
		t.Errorf("err = %v, want a *reflist.Refusal of reason Self", err)
	}
	if written.Path != ".capcom/issues/login-flow.md" || written.ETag != "" {
		t.Errorf("written = %+v, want the located issue with no etag", written)
	}
	if after := readIssue(t, s, "login-flow"); after != before {
		t.Errorf("file changed:\n%s", after)
	}
}

func TestRelatedWrites_UnknownReference_FailNotFoundAndLeaveTheFile(t *testing.T) {
	tests := []struct {
		name      string
		write     func(o *Ops) (nodestore.Written, error)
		isLocated bool
	}{
		{name: "add, first unknown", write: func(o *Ops) (nodestore.Written, error) {
			return o.AddRelated("absent", "", "db-schema")
		}},
		{name: "add, other unknown", isLocated: true, write: func(o *Ops) (nodestore.Written, error) {
			return o.AddRelated("login-flow", "", "absent")
		}},
		{name: "remove, first unknown", write: func(o *Ops) (nodestore.Written, error) {
			return o.RemoveRelated("absent", "", "db-schema")
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := relatedIssueText("Build the login", "db-schema")
			o, s := newOps(t, config.Default(), map[string]string{
				"db-schema":  issueText("Design the schema", "open"),
				"login-flow": before,
			})

			written, err := test.write(o)

			if !errors.Is(err, tree.ErrNotFound) {
				t.Errorf("err = %v, want one matching tree.ErrNotFound", err)
			}
			if isLocated := written.ID == "login-flow"; isLocated != test.isLocated || written.ETag != "" {
				t.Errorf("written = %+v, want located %v with no etag", written, test.isLocated)
			}
			if after := readIssue(t, s, "login-flow"); after != before {
				t.Errorf("file changed:\n%s", after)
			}
		})
	}
}

func TestRelatedWrites_StaleIfMatch_FailWithAConflictAndLeaveTheFile(t *testing.T) {
	tests := []struct {
		name  string
		write func(o *Ops) error
	}{
		{name: "add", write: func(o *Ops) error {
			_, err := o.AddRelated("login-flow", staleETag, "build-pipeline")
			return err
		}},
		{name: "remove", write: func(o *Ops) error {
			_, err := o.RemoveRelated("login-flow", staleETag, "db-schema")
			return err
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := relatedIssueText("Build the login", "db-schema")
			o, s := newOps(t, config.Default(), map[string]string{
				"build-pipeline": issueText("Build the pipeline", "open"),
				"db-schema":      issueText("Design the schema", "open"),
				"login-flow":     before,
			})

			err := test.write(o)

			var conflict *nodestore.ConflictError
			if !errors.As(err, &conflict) {
				t.Errorf("err = %v, want a *nodestore.ConflictError", err)
			}
			if after := readIssue(t, s, "login-flow"); after != before {
				t.Errorf("file changed:\n%s", after)
			}
		})
	}
}

func TestRemoveRelated_EitherOrder_RemovesTheLinkFromItsHolder(t *testing.T) {
	tests := []struct {
		name  string
		first string
		other string
	}{
		{name: "from the holder", first: "login-flow", other: "db-schema"},
		{name: "from the other side", first: "db-schema", other: "login-flow"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			o, s := newOps(t, config.Default(), map[string]string{
				"db-schema":  issueText("Design the schema", "open"),
				"login-flow": relatedIssueText("Build the login", "db-schema"),
			})

			written, err := o.RemoveRelated(test.first, "", test.other)

			if err != nil {
				t.Fatalf("RemoveRelated: %v", err)
			}
			after := readIssue(t, s, "login-flow")
			if strings.Contains(after, "related:") || written.ID != "login-flow" || written.ETag == "" {
				t.Errorf("written = %+v, file:\n%s", written, after)
			}
		})
	}
}

func TestRemoveRelated_NotLinked_IsARefusalBesideTheLocatedFirstIssue(t *testing.T) {
	before := issueText("Build the login", "open")
	o, s := newOps(t, config.Default(), map[string]string{
		"db-schema":  issueText("Design the schema", "open"),
		"login-flow": before,
	})

	written, err := o.RemoveRelated("login-flow", "", "db-schema")

	var refusal *reflist.Refusal
	var change *ChangeError
	if !errors.As(err, &refusal) || refusal.Reason != reflist.ReasonNotFound || errors.As(err, &change) {
		t.Fatalf("err = %v, want a bare *reflist.Refusal of reason NotFound", err)
	}
	if refusal.Holder != "db-schema" || refusal.ID != "login-flow" {
		t.Errorf("refusal = %+v, want the other issue as holder and the first as id", refusal)
	}
	if written.Path != ".capcom/issues/login-flow.md" || written.ETag != "" {
		t.Errorf("written = %+v, want the located first issue with no etag", written)
	}
	if after := readIssue(t, s, "login-flow"); after != before {
		t.Errorf("file changed:\n%s", after)
	}
}

func TestRemoveRelated_NameMatchingNoIssueAndNoEntry_IsAChangeErrorAtTheFirstFile(t *testing.T) {
	before := relatedIssueText("Build the login", "db-schema")
	o, s := newOps(t, config.Default(), map[string]string{
		"db-schema":  issueText("Design the schema", "open"),
		"login-flow": before,
	})

	written, err := o.RemoveRelated("login-flow", "", "absent")

	var change *ChangeError
	var refusal *reflist.Refusal
	if !errors.As(err, &change) || change.Path != ".capcom/issues/login-flow.md" ||
		!errors.As(err, &refusal) || refusal.Reason != reflist.ReasonNotFound {
		t.Errorf("err = %v, want a *ChangeError at the file wrapping a NotFound *reflist.Refusal", err)
	}
	if written.ID != "login-flow" {
		t.Errorf("written = %+v, want the located first issue", written)
	}
	if after := readIssue(t, s, "login-flow"); after != before {
		t.Errorf("file changed:\n%s", after)
	}
}
