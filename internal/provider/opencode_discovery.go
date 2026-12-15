package provider

import (
	"encoding/json"
	"strings"
)

// OpenCodeGoCatalogModel reads Console's shared list for one adapter. Never use
// a base_url in a response to redirect requests or credentials. The API map
// describes native protocols, while existing translated connections also work.
func OpenCodeGoCatalogModel(route string, raw json.RawMessage) ModelInfo {
	var row struct {
		ID, Name, Type string
		Recommended    string `json:"recommended_api"`
		API            map[string]json.RawMessage
		Modalities     struct{ Input []string }
		Limit          struct{ Context, Output int }
		Capabilities   struct {
			Reasoning struct {
				Supported bool
				Effort    []string
			}
		}
	}
	if json.Unmarshal(raw, &row) != nil || strings.TrimSpace(row.ID) == "" || (row.Type != "" && row.Type != "chat") {
		return ModelInfo{}
	}
	kind, base := routeKind(route), OpenCodeGoBaseURL(route)
	info, known := OpenCodeGoModelInfo(kind, base, row.ID)
	if row.Type == "" {
		// Older catalogs only declared IDs. Do not infer future models from them.
		return info
	}
	apiRoute := func(api string) string {
		switch api {
		case "chat-completions", "interactions", "generate-content":
			return OpenCodeGoRouteChat
		case "messages":
			return OpenCodeGoRouteAnthropic
		case "responses":
			return OpenCodeGoRouteResponses
		}
		return ""
	}
	recommended := apiRoute(row.Recommended)
	allowed := known || recommended == route
	for api := range row.API {
		allowed = allowed || apiRoute(api) == route
	}
	if !allowed {
		return ModelInfo{}
	}
	info.ID, info.API, info.BaseURL = strings.TrimSpace(row.ID), expectedCatalogAPI(kind), base
	info.RecommendedRoute = recommended
	if row.Name != "" {
		info.Name = row.Name
	}
	if len(row.Modalities.Input) > 0 {
		info.InputModalities = []ModelModality{ModalityText}
		for _, input := range row.Modalities.Input {
			if input == "image" || strings.HasPrefix(input, "image/") {
				info.InputModalities = append(info.InputModalities, ModalityImage)
				break
			}
		}
	}
	if row.Limit.Context > 0 {
		info.ContextWindow = row.Limit.Context
	}
	if row.Limit.Output > 0 {
		info.MaxOutputTokens = row.Limit.Output
	}
	info.Reasoning = row.Capabilities.Reasoning.Supported
	info.ReasoningEfforts = row.Capabilities.Reasoning.Effort
	return info
}
