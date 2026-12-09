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
	"strings"
	"testing"

	"aicr.run/pkg/errors"
	"aicr.run/pkg/errors/errorstest"
)

func TestLoadComponentRegistry_InferenceGateway(t *testing.T) {
	tests := []struct {
		name        string
		declaration string
		want        *InferenceGatewayConfig
		wantErr     string
	}{
		{name: "absent"},
		{
			name:        "gatewayClass alone",
			declaration: "      gatewayClass: example-class\n",
			want:        &InferenceGatewayConfig{GatewayClass: "example-class"},
		},
		{
			name: "every field",
			declaration: "      gatewayClass: example-class\n      gateway: edge-gateway\n" +
				"      dataPlane: gateway-address\n",
			want: &InferenceGatewayConfig{
				GatewayClass: "example-class", Gateway: "edge-gateway", DataPlane: InferenceGatewayDataPlaneGatewayAddress,
			},
		},
		{
			name:        "service-endpoints data plane",
			declaration: "      gatewayClass: example-class\n      dataPlane: service-endpoints\n",
			want: &InferenceGatewayConfig{
				GatewayClass: "example-class", DataPlane: InferenceGatewayDataPlaneServiceEndpoints,
			},
		},
		{
			name:        "missing gatewayClass",
			declaration: "      dataPlane: gateway-address\n",
			wantErr:     "inferenceGateway.gatewayClass is required",
		},
		{
			name:        "unknown dataPlane",
			declaration: "      gatewayClass: example-class\n      dataPlane: tcp-dial\n",
			wantErr:     `inferenceGateway.dataPlane "tcp-dial" is not one of`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			entry := "  - name: example\n    displayName: Example\n" +
				"    helm:\n      defaultChart: example/chart\n      defaultVersion: 1.0.0\n"
			if tt.declaration != "" {
				entry += "    inferenceGateway:\n" + tt.declaration
			}
			dp := newInMemoryProvider("registry-inference-gateway-"+tt.name, map[string][]byte{
				"registry.yaml": fmt.Appendf(nil, "apiVersion: %s\nkind: %s\ncomponents:\n%s",
					ComponentRegistryAPIVersion, ComponentRegistryKind, entry),
			})
			t.Cleanup(func() { EvictCachedRegistry(dp) })

			registry, err := GetComponentRegistryFor(dp)
			if tt.wantErr != "" {
				errorstest.WantError(t, err, errors.ErrCodeInvalidRequest, tt.wantErr)
				return
			}
			if err != nil {
				t.Fatalf("GetComponentRegistryFor() error = %v", err)
			}
			got := registry.Get("example").InferenceGateway
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("InferenceGateway = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestComponentRegistry_ValidateInferenceGateway(t *testing.T) {
	registry := &ComponentRegistry{Components: []ComponentConfig{
		{Name: "valid", DisplayName: "valid", InferenceGateway: &InferenceGatewayConfig{GatewayClass: "valid-class"}},
		{Name: "classless", DisplayName: "classless", InferenceGateway: &InferenceGatewayConfig{}},
		{Name: "probe", DisplayName: "probe", InferenceGateway: &InferenceGatewayConfig{GatewayClass: "probe-class", DataPlane: "tcp-dial"}},
	}}
	errs := registry.Validate()
	if len(errs) != 2 {
		t.Fatalf("Validate() = %v, want one error for each malformed declaration", errs)
	}
	for i, want := range []string{`"classless"`, `"probe"`} {
		errorstest.WantReportedCode(t, errs[i], errors.ErrCodeInvalidRequest)
		if !strings.Contains(errs[i].Error(), want) {
			t.Errorf("Validate()[%d] = %q, want it to name %s", i, errs[i], want)
		}
	}
}
