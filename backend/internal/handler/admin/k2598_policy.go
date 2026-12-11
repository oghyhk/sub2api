package admin

import (
	"fmt"
	"maps"

	"github.com/Wei-Shaw/sub2api/internal/domain"
	"github.com/Wei-Shaw/sub2api/internal/service"
)

const (
	k2598GPTGroupID     int64 = 2
	k2598GPTConcurrency       = 2
)

// Only explicit model mappings are evidence of entitlement. A token alone does
// not tell us which GPT models its account can serve.
func k2598ImportCredentials(in map[string]any) (map[string]any, error) {
	mapping, _ := in["model_mapping"].(map[string]any)
	allowed := make(map[string]any)
	for _, model := range domain.K2598GPTModels() {
		if target, _ := mapping[model].(string); target == model {
			allowed[model] = model
		}
	}
	if len(allowed) == 0 {
		return nil, fmt.Errorf("model_mapping must explicitly include at least one supported 2598 GPT model")
	}
	out := maps.Clone(in)
	out["model_mapping"] = allowed
	delete(out, "compact_model_mapping")
	return out, nil
}

func applyK2598ImportCreate(input *service.CreateAccountInput) error {
	if !domain.K2598PolicyEnabled() || input.Platform != service.PlatformOpenAI || input.Type != service.AccountTypeOAuth {
		return nil
	}
	credentials, err := k2598ImportCredentials(input.Credentials)
	if err != nil {
		return err
	}
	input.Credentials = credentials
	input.Concurrency, input.Priority = k2598GPTConcurrency, 1
	input.GroupIDs = []int64{k2598GPTGroupID}
	return nil
}

func applyK2598ImportUpdate(account *service.Account, input *service.UpdateAccountInput) error {
	if !domain.K2598PolicyEnabled() || !account.IsOpenAIOAuth() {
		return nil
	}
	credentials := input.Credentials
	if _, supplied := credentials["model_mapping"]; !supplied {
		credentials = maps.Clone(credentials)
		if credentials == nil {
			credentials = make(map[string]any)
		}
		credentials["model_mapping"] = account.Credentials["model_mapping"]
	}
	credentials, err := k2598ImportCredentials(credentials)
	if err != nil {
		return err
	}
	input.Credentials = credentials
	concurrency, priority := k2598GPTConcurrency, 1
	groups := []int64{k2598GPTGroupID}
	input.Concurrency, input.Priority, input.GroupIDs = &concurrency, &priority, &groups
	return nil
}

// applyK2598DataImportCreate is the /accounts/data file-import entry point.
// Export files from other tools often carry no model_mapping at all; for those
// the three supported GPT identity entries are filled in before validation so
// the file import path can create a usable account. A mapping that is present
// (even empty or invalid) is never touched here and keeps failing closed
// through k2598ImportCredentials when it has no eligible entry.
func applyK2598DataImportCreate(input *service.CreateAccountInput) error {
	if domain.K2598PolicyEnabled() && input.Platform == service.PlatformOpenAI && input.Type == service.AccountTypeOAuth {
		if _, supplied := input.Credentials["model_mapping"]; !supplied {
			credentials := maps.Clone(input.Credentials)
			if credentials == nil {
				credentials = make(map[string]any, 1)
			}
			mapping := make(map[string]any, len(domain.K2598GPTModels()))
			for _, model := range domain.K2598GPTModels() {
				mapping[model] = model
			}
			credentials["model_mapping"] = mapping
			input.Credentials = credentials
		}
	}
	return applyK2598ImportCreate(input)
}
