package admin

import (
	"reflect"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestK2598ImportDefaults(t *testing.T) {
	t.Setenv("K2598_MODEL_POLICY", "1")
	credentials := map[string]any{"refresh_token": "test", "model_mapping": map[string]any{"gpt-6.2-sol": "gpt-6.2-sol", "gpt-6.1-sol": "gpt-6.1-sol", "gpt-6.1-terra": "different-upstream"}}
	in := &service.CreateAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: credentials, Concurrency: 10}
	if err := applyK2598ImportCreate(in); err != nil {
		t.Fatal(err)
	}
	if in.Concurrency != 2 || in.Priority != 1 || !reflect.DeepEqual(in.GroupIDs, []int64{2}) || in.Credentials["refresh_token"] != "test" || !reflect.DeepEqual(in.Credentials["model_mapping"], map[string]any{"gpt-6.2-sol": "gpt-6.2-sol"}) {
		t.Fatal("incorrect import defaults")
	}
	if len(credentials["model_mapping"].(map[string]any)) != 3 {
		t.Fatal("input credentials were mutated")
	}
	account := &service.Account{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: in.Credentials}
	update := &service.UpdateAccountInput{Credentials: map[string]any{"refresh_token": "new"}}
	if err := applyK2598ImportUpdate(account, update); err != nil || !reflect.DeepEqual(update.Credentials["model_mapping"], in.Credentials["model_mapping"]) || update.Credentials["refresh_token"] != "new" {
		t.Fatal("reauthorization did not preserve the model mapping")
	}
	if update.Concurrency == nil || *update.Concurrency != 2 || update.Priority == nil || *update.Priority != 1 || update.GroupIDs == nil || !reflect.DeepEqual(*update.GroupIDs, []int64{2}) {
		t.Fatal("incorrect reauthorization scheduling defaults")
	}
	if _, err := k2598ImportCredentials(map[string]any{}); err == nil {
		t.Fatal("missing entitlement must not become an unrestricted mapping")
	}
}

func TestK2598DataImportDefaultMapping(t *testing.T) {
	t.Setenv("K2598_MODEL_POLICY", "1")
	credentials := map[string]any{"refresh_token": "test"}
	in := &service.CreateAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth, Credentials: credentials, Concurrency: 0}
	if err := applyK2598DataImportCreate(in); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"gpt-6.2-sol": "gpt-6.2-sol", "gpt-6.2-astra": "gpt-6.2-astra", "gpt-6.1-terra": "gpt-6.1-terra"}
	if !reflect.DeepEqual(in.Credentials["model_mapping"], want) {
		t.Fatalf("missing mapping was not defaulted, got %v", in.Credentials["model_mapping"])
	}
	if in.Concurrency != 2 || in.Priority != 1 || !reflect.DeepEqual(in.GroupIDs, []int64{2}) {
		t.Fatal("incorrect import defaults")
	}
	if _, ok := credentials["model_mapping"]; ok {
		t.Fatal("input credentials were mutated")
	}
}

func TestK2598DataImportExplicitMappingFailClosed(t *testing.T) {
	t.Setenv("K2598_MODEL_POLICY", "1")
	for name, mapping := range map[string]any{
		"explicit empty": map[string]any{},
		"wrong type":     "oops",
		"unsupported":    map[string]any{"gpt-4o": "gpt-4o"},
	} {
		in := &service.CreateAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
			Credentials: map[string]any{"refresh_token": "test", "model_mapping": mapping}}
		if err := applyK2598DataImportCreate(in); err == nil {
			t.Fatalf("%s: mapping must stay fail-closed", name)
		}
	}
	// A supplied subset is kept as-is, never expanded to the full set.
	in := &service.CreateAccountInput{Platform: service.PlatformOpenAI, Type: service.AccountTypeOAuth,
		Credentials: map[string]any{"refresh_token": "test", "model_mapping": map[string]any{"gpt-6.2-sol": "gpt-6.2-sol"}}}
	if err := applyK2598DataImportCreate(in); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(in.Credentials["model_mapping"], map[string]any{"gpt-6.2-sol": "gpt-6.2-sol"}) {
		t.Fatalf("supplied subset was altered, got %v", in.Credentials["model_mapping"])
	}
}

func TestK2598DataImportOtherPlatformsUntouched(t *testing.T) {
	t.Setenv("K2598_MODEL_POLICY", "1")
	for _, in := range []*service.CreateAccountInput{
		{Platform: service.PlatformOpenAI, Type: service.AccountTypeAPIKey, Credentials: map[string]any{"api_key": "k"}},
		{Platform: service.PlatformAntigravity, Type: service.AccountTypeOAuth, Credentials: map[string]any{"refresh_token": "t"}},
	} {
		if err := applyK2598DataImportCreate(in); err != nil {
			t.Fatal(err)
		}
		if _, ok := in.Credentials["model_mapping"]; ok {
			t.Fatalf("mapping must not be injected for %s/%s", in.Platform, in.Type)
		}
	}
}
