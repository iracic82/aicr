// Copyright (c) 2026, NVIDIA CORPORATION & AFFILIATES.  All rights reserved.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package v1

import (
	"fmt"
	"sort"
	"strings"

	"aicr.run/pkg/deprecation"
	"aicr.run/pkg/errors"
	"aicr.run/pkg/recipe"
	"k8s.io/apimachinery/pkg/util/validation"
)

// warnDeprecated is deprecation.Warn, a variable so tests can observe each
// notice without depending on the process-wide once-per-subject record.
var warnDeprecated = deprecation.Warn

// Fields of a recipe.InferenceGatewayConfig, as a declaration spells them.
const (
	inferenceGatewayClassField     = "gatewayClass"
	inferenceGatewayNameField      = "gateway"
	inferenceGatewayDataPlaneField = "dataPlane"
)

// Where a componentRef declares its inference gateway, as an error names it.
const (
	inferenceGatewayPath         = "inferenceGateway"
	inferenceGatewayOverridePath = "overrides." + recipe.InferenceGatewayOverrideKey
)

// DefaultInferenceGatewayName is the Gateway object name a profile uses when
// its declaration sets none; the AICR-shipped agentgateway manifest creates a
// Gateway of this name.
const DefaultInferenceGatewayName = "inference-gateway"

// GatewayDataPlaneProbe names how the inference-gateway validators confirm a
// gateway's data plane is serving. A controller that provisions a Service for
// its proxy is observed through that Service's EndpointSlices. A data plane
// that is not a Kubernetes workload (a hardware or DPU-hosted proxy) carries
// its address in the Gateway object and is observed there.
type GatewayDataPlaneProbe string

const (
	GatewayProbeServiceEndpoints GatewayDataPlaneProbe = recipe.InferenceGatewayDataPlaneServiceEndpoints
	GatewayProbeGatewayAddress   GatewayDataPlaneProbe = recipe.InferenceGatewayDataPlaneGatewayAddress
)

// InferenceGatewayProfile is what the inference-gateway conformance check
// and the performance validator's gateway-epp mode read instead of literals. Namespace is the resolved componentRef's
// namespace, hydrated from the registry at recipe resolution, or the built-in
// default when the ref carries none.
type InferenceGatewayProfile struct {
	Component    string
	GatewayClass string
	GatewayName  string
	Namespace    string
	Probe        GatewayDataPlaneProbe
}

// builtinAgentgateway is the inference gateway AICR ships; its profile is the
// fallback for validators that run without a recipe.
const builtinAgentgateway = "agentgateway"

// builtinInferenceGatewayProfiles is the profile of each implementation AICR
// ships, for a ref that carries no declaration of its own: one in a recipe
// saved before the registry declared the gateway, or one resolved against a
// --data registry that replaces the entry without declaring it.
// recipes/registry.yaml declares the same values. A declaration on the ref
// replaces them field by field, and the namespace follows the ref.
var builtinInferenceGatewayProfiles = map[string]InferenceGatewayProfile{
	builtinAgentgateway: {
		Component:    builtinAgentgateway,
		GatewayClass: builtinAgentgateway,
		GatewayName:  DefaultInferenceGatewayName,
		Namespace:    "agentgateway-system",
		Probe:        GatewayProbeServiceEndpoints,
	},
}

// gatewayControlPlaneNameMarkers identify control-plane components (controller
// manager, webhook, metrics) that a gateway implementation deploys under the
// Gateway's name prefix; they are not the data-plane proxy and must not be
// counted as one.
var gatewayControlPlaneNameMarkers = []string{"controller-manager", "webhook", "metrics"}

// DefaultInferenceGatewayProfile is the profile a validator falls back to when
// it runs without a recipe: the AICR-shipped agentgateway in its registry
// namespace, which is what every validator assumed before profiles existed.
func DefaultInferenceGatewayProfile() InferenceGatewayProfile {
	return builtinInferenceGatewayProfiles[builtinAgentgateway]
}

// IsProxyName reports whether name is the Gateway's data-plane proxy Service
// or EndpointSlice: the Gateway's own name, or that name with a "-" suffix
// that does not mark a control-plane component. The match is exact-or-prefix
// rather than substring because the Gateway name is whatever the recipe
// chose, and a short name would otherwise claim unrelated objects in the
// namespace; the markers are matched on the suffix alone so a Gateway whose
// own name carries one (metrics-gateway) still matches its proxy. The
// conformance check and the performance validator share this predicate so
// readiness, exposure and the benchmark target agree on which Service is the
// proxy.
func (p InferenceGatewayProfile) IsProxyName(name string) bool {
	if p.GatewayName == "" || name == "" {
		return false
	}
	if name == p.GatewayName {
		return true
	}
	suffix, suffixed := strings.CutPrefix(name, p.GatewayName+"-")
	if !suffixed {
		return false
	}
	for _, marker := range gatewayControlPlaneNameMarkers {
		if strings.Contains(suffix, marker) {
			return false
		}
	}
	return true
}

// ResolveInferenceGatewayProfile finds the one enabled component among refs
// that is an inference gateway: its componentRef carries an inferenceGateway
// declaration, hydrated from the registry at recipe resolution, or it is a
// built-in implementation. found is false when no component is an inference
// gateway, which is the capability-gated skip. More than one enabled gateway
// is an error: routes and the performance validator need a single Gateway to
// attach to. A malformed declaration is an error, not a fallback: the recipe
// claims a gateway it cannot describe.
//
// A ref that declares recipe.InferenceGatewayOverrideKey is still read through
// v1.x with a deprecation warning. Its fields replace the declaration's, as
// they replaced a built-in's before the registry carried the declaration.
func ResolveInferenceGatewayProfile(refs []recipe.ComponentRef) (profile InferenceGatewayProfile, found bool, err error) {
	var declared []InferenceGatewayProfile
	for i := range refs {
		ref := &refs[i]
		if !ref.IsEnabled() {
			continue
		}
		p, isGateway, refErr := inferenceGatewayProfileFromRef(ref)
		if refErr != nil {
			return InferenceGatewayProfile{}, false, refErr
		}
		if isGateway {
			declared = append(declared, p)
		}
	}
	switch len(declared) {
	case 0:
		return InferenceGatewayProfile{}, false, nil
	case 1:
		return declared[0], true, nil
	default:
		names := make([]string, 0, len(declared))
		for _, p := range declared {
			names = append(names, p.Component)
		}
		sort.Strings(names)
		return InferenceGatewayProfile{}, false, errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("recipe enables more than one inference gateway component [%s]; exactly one may be enabled",
				strings.Join(names, ", ")))
	}
}

func inferenceGatewayProfileFromRef(ref *recipe.ComponentRef) (InferenceGatewayProfile, bool, error) {
	profile, builtin := builtinInferenceGatewayProfiles[ref.Name]
	raw, overridden := ref.Overrides[recipe.InferenceGatewayOverrideKey]
	if !builtin && !overridden && ref.InferenceGateway == nil {
		return InferenceGatewayProfile{}, false, nil
	}
	if !builtin {
		profile = InferenceGatewayProfile{
			Component:   ref.Name,
			GatewayName: DefaultInferenceGatewayName,
			Probe:       GatewayProbeServiceEndpoints,
		}
	}

	// In precedence order, lowest first.
	type declaration struct {
		path   string
		fields recipe.InferenceGatewayConfig
	}
	var declarations []declaration
	if ref.InferenceGateway != nil {
		declarations = append(declarations, declaration{inferenceGatewayPath, *ref.InferenceGateway})
	}
	if overridden {
		warnDeprecated(recipe.InferenceGatewayOverrideNotice())
		fields, err := parseInferenceGatewayOverride(ref.Name, raw)
		if err != nil {
			return InferenceGatewayProfile{}, false, err
		}
		declarations = append(declarations, declaration{inferenceGatewayOverridePath, fields})
	}

	// Each path is the declaration that last set the value, which is the one
	// an error about that value has to name.
	path, classPath, namePath := inferenceGatewayPath, inferenceGatewayPath, inferenceGatewayPath
	for _, d := range declarations {
		path = d.path
		if d.fields.GatewayClass != "" {
			profile.GatewayClass, classPath = d.fields.GatewayClass, d.path
		}
		if d.fields.Gateway != "" {
			profile.GatewayName, namePath = d.fields.Gateway, d.path
		}
		if d.fields.DataPlane == "" {
			continue
		}
		probe := GatewayDataPlaneProbe(d.fields.DataPlane)
		if probe != GatewayProbeServiceEndpoints && probe != GatewayProbeGatewayAddress {
			return InferenceGatewayProfile{}, false, errors.New(errors.ErrCodeInvalidRequest,
				fmt.Sprintf("component %q: %s.%s %q is not one of %q, %q",
					ref.Name, d.path, inferenceGatewayDataPlaneField, d.fields.DataPlane,
					GatewayProbeServiceEndpoints, GatewayProbeGatewayAddress))
		}
		profile.Probe = probe
	}

	if ref.Namespace != "" {
		profile.Namespace = ref.Namespace
	}
	if profile.GatewayClass == "" {
		return InferenceGatewayProfile{}, false, errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("component %q declares %s without %s", ref.Name, path, inferenceGatewayClassField))
	}
	if profile.Namespace == "" {
		return InferenceGatewayProfile{}, false, errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("component %q is an inference gateway but has no resolved namespace; set componentRef.namespace or the registry defaultNamespace", ref.Name))
	}
	// The names are rendered into the kubectl reproduction commands the
	// inference-gateway check records on its evidence page and used as API
	// object names by both consumers, so a value that is not a Kubernetes
	// object name (a leading dash reads as a flag) is refused here, at
	// resolution, rather than inside a validator Job.
	for _, check := range []struct {
		field, value string
		problems     []string
	}{
		{classPath + "." + inferenceGatewayClassField, profile.GatewayClass, validation.IsDNS1123Subdomain(profile.GatewayClass)},
		{namePath + "." + inferenceGatewayNameField, profile.GatewayName, validation.IsDNS1123Subdomain(profile.GatewayName)},
		{"namespace", profile.Namespace, validation.IsDNS1123Label(profile.Namespace)},
	} {
		if len(check.problems) > 0 {
			return InferenceGatewayProfile{}, false, errors.New(errors.ErrCodeInvalidRequest,
				fmt.Sprintf("component %q: %s %q is not a valid Kubernetes name: %s",
					ref.Name, check.field, check.value, strings.Join(check.problems, "; ")))
		}
	}
	return profile, true, nil
}

// parseInferenceGatewayOverride reads the mapping a componentRef carries
// under recipe.InferenceGatewayOverrideKey. Overrides are untyped chart
// values, so the shape is checked here; an empty value is refused because a
// typed declaration reads an empty field as unset.
func parseInferenceGatewayOverride(component string, raw any) (recipe.InferenceGatewayConfig, error) {
	var declared recipe.InferenceGatewayConfig
	fields, ok := raw.(map[string]any)
	if !ok {
		return declared, errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("component %q: %s must be a mapping", component, inferenceGatewayOverridePath))
	}
	for _, key := range sortedKeys(fields) {
		value, ok := fields[key].(string)
		if !ok {
			return declared, errors.New(errors.ErrCodeInvalidRequest,
				fmt.Sprintf("component %q: %s.%s must be a string", component, inferenceGatewayOverridePath, key))
		}
		switch key {
		case inferenceGatewayClassField:
			declared.GatewayClass = value
		case inferenceGatewayNameField:
			declared.Gateway = value
		case inferenceGatewayDataPlaneField:
			declared.DataPlane = value
		default:
			return declared, errors.New(errors.ErrCodeInvalidRequest,
				fmt.Sprintf("component %q: unknown %s key %q", component, inferenceGatewayOverridePath, key))
		}
		if value == "" {
			return declared, errors.New(errors.ErrCodeInvalidRequest,
				fmt.Sprintf("component %q: %s.%s may not be empty", component, inferenceGatewayOverridePath, key))
		}
	}
	return declared, nil
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
