package domain

import "os"

const K2598Hydrogen = "gemini-4-hydrogen"

// K2598PolicyEnabled opts this deployment into the restricted model catalog.
func K2598PolicyEnabled() bool { return os.Getenv("K2598_MODEL_POLICY") == "1" }

func K2598GPTModels() []string {
	return []string{"gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra"}
}

func K2598GPTModel(model string) bool {
	switch model {
	case "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.1-terra":
		return true
	}
	return false
}

func K2598ModelAllowed(model string) bool {
	return model == K2598Hydrogen || K2598GPTModel(model)
}
