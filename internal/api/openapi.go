//go:generate go run github.com/9renpoto/castd/cmd/openapi -o ../../public/openapi.yaml

package api

import (
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/9renpoto/castd/internal/config"
)

// Document renders the OpenAPI 3.1 description of the management API from the
// same Huma operations that serve it.
func Document(cfg config.Config) ([]byte, error) {
	s := &server{cfg: cfg}
	mux := http.NewServeMux()
	api := s.register(mux)
	doc := api.OpenAPI()
	finalizeDocument(doc)
	return doc.YAML()
}

func finalizeDocument(doc *huma.OpenAPI) {
	for _, path := range []string{"/healthz", "/api/episodes"} {
		if item := doc.Paths[path]; item != nil && item.Get != nil {
			// Huma documents validation failures as 422, but newAPIError maps
			// them to 400 for this API.
			delete(item.Get.Responses, "422")
		}
	}
	if item := doc.Paths["/api/episodes/{id}"]; item != nil {
		if item.Get != nil {
			delete(item.Get.Responses, "422")
		}
		if item.Delete != nil {
			delete(item.Delete.Responses, "422")
		}
		if item.Put != nil {
			// PUT returns 201 when the episode is created and 200 when it is
			// replaced. Huma only documents the default 200 response.
			item.Put.Responses["201"] = &huma.Response{
				Description: "Created",
				Content: map[string]*huma.MediaType{
					"application/json": {
						Schema: &huma.Schema{Ref: "#/components/schemas/EpisodeResponse"},
					},
				},
			}
		}
	}
}
