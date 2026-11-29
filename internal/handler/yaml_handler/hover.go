package yamlhandler

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mrjosh/helm-ls/internal/lsp/symboltable"
	"github.com/mrjosh/helm-ls/internal/protocol"
	"github.com/mrjosh/helm-ls/internal/util"
	lsp "go.lsp.dev/protocol"
)

// Hover implements handler.LangHandler.
func (h *YamlHandler) Hover(ctx context.Context, params *lsp.HoverParams) (*lsp.Hover, error) {
	logger.Debug("YamlHandler Hover", params)

	yamlResult, yamllsErr := h.yamllsConnector.CallHover(ctx, *params)
	path, yamlPathErr := h.getYamlPath(params.TextDocument.URI, params.Position)
	templateContext := symboltable.TemplateContextFromYAMLPath(path)

	if yamlPathErr != nil {
		// do not show the yamlPathErr since it will provide a lot of noise
		//(e.g. when hovering over comment or other nodes that have no path)
		return yamlResult, yamllsErr
	}

	valuesResult, valuesErr := h.otherValuesFilesHover(params, templateContext)

	yamllsValue := ""
	var yamllsRange *lsp.Range
	if yamlResult != nil {
		yamllsValue = yamlResult.Contents.Value
		yamllsRange = yamlResult.Range
	}

	result := protocol.BuildHoverResponse(yamllsValue+"\n\n"+templateContext.Format()+"\n\n"+valuesResult, yamllsRange)

	// IDEA: get the definitions from other values files and include comments (documentation) in the result

	return result, errors.Join(yamllsErr, valuesErr)
}

func (h *YamlHandler) otherValuesFilesHover(params *lsp.HoverParams, templateContext symboltable.TemplateContext) (string, error) {
	chart, err := h.chartStore.GetChartForDoc(params.TextDocument.URI)
	if err != nil {
		return "", fmt.Errorf("getting Hover failed for document, could not get chart for document: %w", err)
	}
	var (
		valuesFiles  = chart.ResolveValueFiles(templateContext, h.chartStore)
		hoverResults = protocol.HoverResultsWithFiles{}
	)
	for _, valuesFiles := range valuesFiles {
		for _, valuesFile := range valuesFiles.ValuesFiles.AllValuesFiles() {
			if valuesFile.URI == params.TextDocument.URI {
				// skip current document
				continue
			}
			logger.Debug(fmt.Sprintf("Looking for selector: %s in values %v", strings.Join(valuesFiles.Selector, "."), valuesFile.Values))
			result, err := util.GetTableOrValueForSelector(valuesFile.Values, valuesFiles.Selector)

			if err == nil {
				hoverResults = append(hoverResults, protocol.HoverResultWithFile{URI: valuesFile.URI, Value: result})
			}
		}
	}
	valuesResult := hoverResults.FormatYaml(h.chartStore.RootURI)
	return valuesResult, nil
}
