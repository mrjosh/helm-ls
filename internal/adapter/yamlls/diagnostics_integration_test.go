//go:build integration

package yamlls

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/mrjosh/helm-ls/internal/lsp/document"
	"github.com/mrjosh/helm-ls/internal/util"
	"github.com/stretchr/testify/assert"
	"go.lsp.dev/protocol"
	lsp "go.lsp.dev/protocol"
	"go.lsp.dev/uri"
)

// must be relative to this file
var TEST_DATA_DIR = "../../../testdata/charts/bitnami/"

func readTestFiles(dir string, channel chan<- string, doneChan chan<- int) {
	libRegEx, e := regexp.Compile(`.*(/|\\)templates(/|\\).*\.ya?ml`)
	if e != nil {
		log.Fatal(e)
		return
	}
	if _, err := os.Stat(dir); os.IsNotExist(err) {
		log.Fatal(err)
		return
	}

	count := 0
	filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if d.Type().IsRegular() && libRegEx.MatchString(path) {
			count++
			channel <- path
		}
		return nil
	})
	doneChan <- count
}

func sendTestFilesToYamlls(documents *document.DocumentStore, yamllsConnector *Connector,
	doneReadingFilesChan <-chan int,
	doneSendingFilesChan chan<- int,
	filesChan <-chan string,
) {
	ownCount := 0
	for {
		select {
		case d := <-filesChan:
			openFile(&testing.T{}, documents, d, yamllsConnector)
			ownCount++
		case count := <-doneReadingFilesChan:
			if count != ownCount {
				log.Fatal("Count mismatch: ", count, " != ", ownCount)
			}
			doneSendingFilesChan <- count
			return
		}
	}
}

func TestYamllsDiagnosticsIntegration(t *testing.T) {
	doneReadingFilesChan := make(chan int)
	doneSendingFilesChan := make(chan int)

	config := util.DefaultConfig.YamllsConfiguration

	yamllsSettings := util.DefaultYamllsSettings
	// disabling yamlls schema store improves performance and
	// removes all schema diagnostics that are not caused by the yaml trimming
	yamllsSettings.Schemas = make(map[string]string)
	yamllsSettings.YamllsSchemaStoreSettings = util.YamllsSchemaStoreSettings{
		Enable: false,
	}
	config.YamllsSettings = yamllsSettings
	yamllsConnector, documents, diagnosticsChan := getYamllsConnector(t, config, &DefaultCustomHandler)

	didOpenChan := make(chan string)
	go readTestFiles(TEST_DATA_DIR, didOpenChan, doneReadingFilesChan)
	go sendTestFilesToYamlls(documents,
		yamllsConnector, doneReadingFilesChan, doneSendingFilesChan, didOpenChan)

	sentCount, diagnosticsCount := 0, 0
	receivedDiagnostics := make(map[uri.URI]lsp.PublishDiagnosticsParams)

	afterCh := time.After(600 * time.Second)
	for {
		if sentCount != 0 && len(receivedDiagnostics) == sentCount {
			fmt.Println("All files checked")
			break
		}
		select {
		case d := <-diagnosticsChan:
			receivedDiagnostics[d.URI] = d
			if len(d.Diagnostics) > 0 {
				diagnosticsCount++
				fmt.Printf("Got diagnostic in %s diagnostics: %v \n", d.URI.Filename(), d.Diagnostics)
			}
		case <-afterCh:
			t.Fatal("Timed out waiting for diagnostics")
		case count := <-doneSendingFilesChan:
			sentCount = count
		}
	}

	fmt.Printf("Checked %d files, found %d diagnostics\n", sentCount, diagnosticsCount)
	assert.LessOrEqual(t, diagnosticsCount, 23)
	assert.Equal(t, 2368, sentCount, "Count of files in test data not equal to actual count")
}

func TestYamllsDiagnosticsIntegrationWithSchema(t *testing.T) {
	t.Parallel()

	config := util.DefaultConfig.YamllsConfiguration
	schemaDir := t.TempDir()
	schemaFile := filepath.Join(schemaDir, "service.schema.json")
	schema := `{
		"$schema": "http://json-schema.org/draft-07/schema#",
		"type": "object",
		"properties": {
			"apiVersion": {"type": "string"},
			"kind": {"enum": ["Service"]},
			"metadata": {"type": "object"},
			"spec": {"type": "object"}
		},
		"additionalProperties": false
	}`
	if err := os.WriteFile(schemaFile, []byte(schema), 0o644); err != nil {
		t.Fatal(err)
	}

	settings := util.DefaultYamllsSettings
	settings.Schemas = map[string]string{
		string(uri.File(schemaFile)): "templates/**",
	}
	settings.YamllsSchemaStoreSettings = util.YamllsSchemaStoreSettings{Enable: false}
	config.YamllsSettings = settings

	workspaceURI := uri.File(filepath.Join("..", "..", "..", "testdata", "example"))
	yamllsConnector, documents, diagnosticsChan := getYamllsConnector(t, config, &DefaultCustomHandler, workspaceURI)
	file := filepath.Join("..", "..", "..", "testdata", "example", "templates", "service.yaml")
	openFile(t, documents, file, yamllsConnector)

	expected := lsp.Diagnostic{
		Range: protocol.Range{
			Start: protocol.Position{
				Line:      1.0,
				Character: 0,
			},
			End: protocol.Position{
				Line:      1,
				Character: 5,
			},
		},
		Severity:           1,
		Code:               0,
		CodeDescription:    nil,
		Source:             "yaml-schema: " + string(uri.File(schemaFile)),
		Message:            "Yamlls: Property wrong is not allowed.",
		Tags:               nil,
		RelatedInformation: nil,
		Data:               map[string]any{},
	}

	diagnostic := []lsp.Diagnostic{}
	afterCh := time.After(10 * time.Second)
	for len(diagnostic) <= 0 {
		select {
		case d := <-diagnosticsChan:
			diagnostic = append(diagnostic, d.Diagnostics...)
		case <-afterCh:
			t.Fatal("Timed out waiting for diagnostics")
		}
	}

	for i := range diagnostic {
		diagnostic[i].Data = map[string]any{}
		diagnostic[i].Code = 0
	}

	const schemaSourcePrefix = "yaml-schema: "
	assert.True(t, strings.HasPrefix(diagnostic[0].Source, schemaSourcePrefix))
	schemaSource := uri.URI(strings.TrimPrefix(diagnostic[0].Source, schemaSourcePrefix))
	schemaSourcePath := filepath.Clean(schemaSource.Filename())
	expectedSchemaPath := filepath.Clean(schemaFile)
	if runtime.GOOS == "windows" {
		schemaSourcePath = strings.ToLower(schemaSourcePath)
		expectedSchemaPath = strings.ToLower(expectedSchemaPath)
	}
	assert.Equal(t, expectedSchemaPath, schemaSourcePath)
	expected.Source = diagnostic[0].Source

	assert.Contains(t, diagnostic, expected)
	assert.Len(t, diagnostic, 1)
}
