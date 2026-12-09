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

package recipe

import (
	"fmt"

	"aicr.run/pkg/deprecation"
	"aicr.run/pkg/errors"
)

// The values of InferenceGatewayConfig.DataPlane.
const (
	InferenceGatewayDataPlaneServiceEndpoints = "service-endpoints"
	InferenceGatewayDataPlaneGatewayAddress   = "gateway-address"
)

// InferenceGatewayConfig declares a component as the recipe's inference
// gateway for the validators (the inference-gateway conformance check and the
// performance validator's gateway-epp mode). A registry entry carries it and
// recipe resolution copies it onto the component's ComponentRef;
// pkg/validator/v1 resolves it into a profile. It is never merged into the
// component's chart values.
type InferenceGatewayConfig struct {
	// GatewayClass is the GatewayClass that programs the Gateway. A registry
	// entry must set it.
	GatewayClass string `json:"gatewayClass,omitempty" yaml:"gatewayClass,omitempty"`

	// Gateway is the Gateway object's name. Empty means inference-gateway.
	Gateway string `json:"gateway,omitempty" yaml:"gateway,omitempty"`

	// DataPlane names how the validators confirm the data plane is serving:
	// service-endpoints or gateway-address. Empty means service-endpoints.
	DataPlane string `json:"dataPlane,omitempty" yaml:"dataPlane,omitempty"`
}

// mergedOver returns c with each field it leaves empty taken from base. Either
// may be nil, and the result aliases neither.
func (c *InferenceGatewayConfig) mergedOver(base *InferenceGatewayConfig) *InferenceGatewayConfig {
	if c == nil && base == nil {
		return nil
	}
	var merged InferenceGatewayConfig
	if base != nil {
		merged = *base
	}
	if c == nil {
		return &merged
	}
	if c.GatewayClass != "" {
		merged.GatewayClass = c.GatewayClass
	}
	if c.Gateway != "" {
		merged.Gateway = c.Gateway
	}
	if c.DataPlane != "" {
		merged.DataPlane = c.DataPlane
	}
	return &merged
}

// InferenceGatewayOverrideKey is the ComponentRef.Overrides key that declared
// an inference gateway before the registry's inferenceGateway field did. The
// value is a mapping with the fields of InferenceGatewayConfig, and
// pkg/validator/v1 reads it through v1.x. Like every override it is merged
// into the component's values, so the chart sees it as a top-level key; the
// key carries no Deprecated marker because recipes use it, not Go callers.
const InferenceGatewayOverrideKey = "inferenceGateway"

// inferenceGatewayOverrideRemovedIn is the release that stops reading
// InferenceGatewayOverrideKey as a declaration.
const inferenceGatewayOverrideRemovedIn = "v2.0.0"

// InferenceGatewayOverrideNotice is the notice owed when a componentRef
// declares its inference gateway through InferenceGatewayOverrideKey.
func InferenceGatewayOverrideNotice() deprecation.Notice {
	return deprecation.Notice{
		Subject:     "componentRef overrides." + InferenceGatewayOverrideKey,
		Replacement: "inferenceGateway on the component's registry entry",
		RemovedIn:   inferenceGatewayOverrideRemovedIn,
		Anchor:      "overridesinferencegateway-on-a-componentref",
	}
}

// validateInferenceGateway rejects a registry inferenceGateway declaration
// that names no GatewayClass or an unknown data plane. An absent declaration
// passes.
func validateInferenceGateway(comp *ComponentConfig) error {
	declared := comp.InferenceGateway
	if declared == nil {
		return nil
	}
	if declared.GatewayClass == "" {
		return errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("registry component %q: inferenceGateway.gatewayClass is required", comp.Name))
	}
	switch declared.DataPlane {
	case "", InferenceGatewayDataPlaneServiceEndpoints, InferenceGatewayDataPlaneGatewayAddress:
		return nil
	default:
		return errors.New(errors.ErrCodeInvalidRequest,
			fmt.Sprintf("registry component %q: inferenceGateway.dataPlane %q is not one of %q, %q",
				comp.Name, declared.DataPlane,
				InferenceGatewayDataPlaneServiceEndpoints, InferenceGatewayDataPlaneGatewayAddress))
	}
}
