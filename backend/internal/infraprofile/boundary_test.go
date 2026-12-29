package infraprofile

import (
	"os"
	"strings"
	"testing"
)

func TestBackendHasNoClusterDependency(t *testing.T) {
	for _, f := range []string{"../../go.mod", "../../go.sum"} {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, dep := range []string{"k8s.io/", "sigs.k8s.io/", "github.com/openshift", "github.com/kubernetes", "helm.sh/"} {
			if strings.Contains(string(b), dep) {
				t.Errorf("%s depends on %s", f, dep)
			}
		}
	}
}
