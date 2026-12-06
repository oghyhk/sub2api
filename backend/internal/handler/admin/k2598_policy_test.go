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
