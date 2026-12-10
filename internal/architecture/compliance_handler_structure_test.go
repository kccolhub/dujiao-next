package architecture

import (
	"os"
	"path/filepath"
	"testing"
)

func TestComplianceModuleRemainsRemoved(t *testing.T) {
	repositoryRoot := findRepositoryRoot(t)
	for _, relativePath := range []string{
		"internal/modules/compliance/application/service.go",
		"internal/modules/compliance/transport/http/routes.go",
		"internal/http/handlers/admin/admin_compliance.go",
		"internal/service/compliance_service.go",
	} {
		path := filepath.Join(repositoryRoot, relativePath)
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected retired compliance path %s to be absent, got %v", path, err)
		}
	}
}
