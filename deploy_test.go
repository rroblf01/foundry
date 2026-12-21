package foundry_test

import (
	"os"
	"strings"
	"testing"
)

func TestDeploymentAssetsExist(t *testing.T) {
	files := []string{
		"Dockerfile",
		".dockerignore",
		"deploy/systemd/foundry.service",
		"deploy/systemd/foundry.env.example",
		"deploy/kubernetes/namespace.yaml",
		"deploy/kubernetes/configmap.yaml",
		"deploy/kubernetes/secret.example.yaml",
		"deploy/kubernetes/serviceaccount.yaml",
		"deploy/kubernetes/deployment.yaml",
		"deploy/kubernetes/service.yaml",
		"deploy/kubernetes/migrate-job.yaml",
		"deploy/kubernetes/ingress.yaml",
		"deploy/kubernetes/hpa.yaml",
		"deploy/kubernetes/pdb.yaml",
		"deploy/kubernetes/kustomization.yaml",
	}
	for _, path := range files {
		info, err := os.Stat(path)
		if err != nil || info.Size() == 0 {
			t.Errorf("missing or empty deployment asset %s: %v", path, err)
		}
	}
	dockerfile, err := os.ReadFile("Dockerfile")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"CGO_ENABLED=0", "USER foundry", "serve", "EXPOSE 8080", "templates", "/out/runtime"} {
		if !strings.Contains(string(dockerfile), want) {
			t.Errorf("Dockerfile missing %q", want)
		}
	}
	deployment, err := os.ReadFile("deploy/kubernetes/deployment.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"/healthz", "/readyz", "readOnlyRootFilesystem: true", "runAsNonRoot: true"} {
		if !strings.Contains(string(deployment), want) {
			t.Errorf("deployment missing %q", want)
		}
	}
	unit, err := os.ReadFile("deploy/systemd/foundry.service")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"NoNewPrivileges=true", "ProtectSystem=strict", "ExecStart=", "Restart=on-failure"} {
		if !strings.Contains(string(unit), want) {
			t.Errorf("systemd unit missing %q", want)
		}
	}
}
