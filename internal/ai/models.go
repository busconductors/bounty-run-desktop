package ai

// DefaultModels returns the models used for fast, prose and critical work
// when none is configured. Providers without a known catalog return "".
func DefaultModels(provider string) (fast, prose, critical string) {
	switch provider {
	case ProviderAnthropic:
		return ModelFast, ModelProse, ModelCritical
	case ProviderVenice:
		return DefaultModel, DefaultModel, DefaultModel
	}
	return "", "", ""
}
