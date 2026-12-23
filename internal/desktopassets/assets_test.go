package desktopassets

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"snmpdesk/internal/httpapi"
	"snmpdesk/internal/jobs"
	"snmpdesk/internal/snmp"
)

func TestEmbeddedAssetsExposeViteIndexAtWebRoot(t *testing.T) {
	webRoot, err := fs.Sub(FS(), "assets")
	if err != nil {
		t.Fatalf("create embedded asset root: %v", err)
	}
	index, err := webRoot.Open("index.html")
	if err != nil {
		t.Fatalf("open embedded frontend index: %v", err)
	}
	defer index.Close()
	info, err := index.Stat()
	if err != nil {
		t.Fatalf("stat embedded frontend index: %v", err)
	}
	if info.IsDir() || info.Size() == 0 {
		t.Fatalf("embedded frontend index is empty or a directory: %#v", info)
	}

	manager := jobs.NewManager(snmp.Client{})
	defer manager.Close()
	response := httptest.NewRecorder()
	httpapi.NewHandler(manager, "", webRoot).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "SNMP Desk") {
		t.Fatalf("serve embedded frontend: status=%d body=%q", response.Code, response.Body.String())
	}
}
