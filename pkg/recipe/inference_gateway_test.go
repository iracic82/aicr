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
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"aicr.run/pkg/deprecation"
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

func captureDeprecationNotices(t *testing.T) *[]deprecation.Notice {
	t.Helper()
	var notices []deprecation.Notice
	previous := warnDeprecated
	warnDeprecated = func(n deprecation.Notice) { notices = append(notices, n) }
	t.Cleanup(func() { warnDeprecated = previous })
	return &notices
}

func TestComponentRefApplyRegistryDefaults_InferenceGateway(t *testing.T) {
	registered := &InferenceGatewayConfig{
		GatewayClass: "example-class", Gateway: "edge-gateway", DataPlane: InferenceGatewayDataPlaneGatewayAddress,
	}
	tests := []struct {
		name       string
		registry   *InferenceGatewayConfig
		ref        ComponentRef
		want       *InferenceGatewayConfig
		wantNotice bool
	}{
		{name: "neither declares one", ref: ComponentRef{Name: "example"}},
		{
			name:     "registry declaration is copied onto the ref",
			registry: registered,
			ref:      ComponentRef{Name: "example"},
			want:     registered,
		},
		{
			name:     "a field the ref sets is kept and the rest are filled in",
			registry: registered,
			ref:      ComponentRef{Name: "example", InferenceGateway: &InferenceGatewayConfig{GatewayClass: "other-class"}},
			want: &InferenceGatewayConfig{
				GatewayClass: "other-class", Gateway: "edge-gateway", DataPlane: InferenceGatewayDataPlaneGatewayAddress,
			},
		},
		{
			name: "ref declaration without a registry one",
			ref:  ComponentRef{Name: "example", InferenceGateway: &InferenceGatewayConfig{GatewayClass: "other-class"}},
			want: &InferenceGatewayConfig{GatewayClass: "other-class"},
		},
		{
			name:     "the deprecated override warns and is left in place",
			registry: registered,
			ref: ComponentRef{Name: "example", Overrides: map[string]any{
				InferenceGatewayOverrideKey: map[string]any{"gatewayClass": "override-class"},
			}},
			want:       registered,
			wantNotice: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notices := captureDeprecationNotices(t)
			config := &ComponentConfig{Name: "example", InferenceGateway: tt.registry}
			ref := tt.ref
			ref.ApplyRegistryDefaults(config)

			got := ref.InferenceGateway
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("InferenceGateway = %+v, want %+v", got, tt.want)
			}
			if got != nil && got == tt.registry {
				t.Error("ref aliases the registry's declaration")
			}
			if tt.wantNotice != (len(*notices) == 1) {
				t.Fatalf("notices = %+v, want notice = %v", *notices, tt.wantNotice)
			}
			if tt.wantNotice {
				if (*notices)[0] != InferenceGatewayOverrideNotice() {
					t.Errorf("notice = %+v, want %+v", (*notices)[0], InferenceGatewayOverrideNotice())
				}
				if _, kept := ref.Overrides[InferenceGatewayOverrideKey]; !kept {
					t.Error("the override was removed from the ref")
				}
			}
		})
	}
}

// The shipped inference recipes take agentgateway's declaration from its
// registry entry.
func TestBuilderHydratesEmbeddedInferenceGateway(t *testing.T) {
	result, err := NewBuilder().BuildFromCriteria(context.Background(),
		&Criteria{Service: CriteriaServiceEKS, Intent: CriteriaIntentInference})
	if err != nil {
		t.Fatalf("BuildFromCriteria() error = %v", err)
	}
	want := InferenceGatewayConfig{
		GatewayClass: "agentgateway", Gateway: "inference-gateway", DataPlane: InferenceGatewayDataPlaneServiceEndpoints,
	}
	for _, ref := range result.ComponentRefs {
		switch {
		case ref.Name == "agentgateway":
			if ref.InferenceGateway == nil || *ref.InferenceGateway != want {
				t.Errorf("agentgateway InferenceGateway = %+v, want %+v", ref.InferenceGateway, want)
			}
			if _, overridden := ref.Overrides[InferenceGatewayOverrideKey]; overridden {
				t.Errorf("agentgateway overrides = %v, want no declaration among the chart values", ref.Overrides)
			}
		case ref.InferenceGateway != nil:
			t.Errorf("%s InferenceGateway = %+v, want none", ref.Name, ref.InferenceGateway)
		}
	}
	if result.GetComponentRef("agentgateway") == nil {
		t.Fatal("the recipe has no agentgateway component")
	}
}

func TestMergeComponentRef_InferenceGateway(t *testing.T) {
	base := &InferenceGatewayConfig{GatewayClass: "base-class", Gateway: "base-gateway"}
	tests := []struct {
		name    string
		base    *InferenceGatewayConfig
		overlay *InferenceGatewayConfig
		want    *InferenceGatewayConfig
	}{
		{name: "neither set"},
		{name: "base set, overlay unset preserves", base: base, want: base},
		{
			name:    "overlay alone",
			overlay: &InferenceGatewayConfig{GatewayClass: "overlay-class", Gateway: "overlay-gateway"},
			want:    &InferenceGatewayConfig{GatewayClass: "overlay-class", Gateway: "overlay-gateway"},
		},
		{
			name:    "overlay fields win, the rest are kept",
			base:    base,
			overlay: &InferenceGatewayConfig{GatewayClass: "overlay-class", DataPlane: InferenceGatewayDataPlaneGatewayAddress},
			want: &InferenceGatewayConfig{
				GatewayClass: "overlay-class", Gateway: "base-gateway", DataPlane: InferenceGatewayDataPlaneGatewayAddress,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var before InferenceGatewayConfig
			if tt.base != nil {
				before = *tt.base
			}
			got := mergeComponentRef(
				ComponentRef{Name: "x", InferenceGateway: tt.base},
				ComponentRef{Name: "x", InferenceGateway: tt.overlay},
			).InferenceGateway
			if (got == nil) != (tt.want == nil) || (got != nil && *got != *tt.want) {
				t.Errorf("InferenceGateway = %+v, want %+v", got, tt.want)
			}
			if tt.base != nil && *tt.base != before {
				t.Errorf("merge changed the base declaration to %+v", *tt.base)
			}
		})
	}
}

// A mixin may not redeclare the gateway of a component the chain already
// carries, as with every other identity field.
func TestMixinComponentRefSafeForMerge_InferenceGateway(t *testing.T) {
	field, safe := mixinComponentRefSafeForMerge(ComponentRef{
		Name: "example", InferenceGateway: &InferenceGatewayConfig{GatewayClass: "example-class"},
	})
	if safe || field != "inferenceGateway" {
		t.Errorf("mixinComponentRefSafeForMerge() = (%q, %v), want (inferenceGateway, false)", field, safe)
	}
}

// TestInferenceGatewayOverrideNoticeIsDocumented checks the notice's removal
// release and that its anchor names a heading on docs/user/deprecations.md.
func TestInferenceGatewayOverrideNoticeIsDocumented(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "user", "deprecations.md"))
	if err != nil {
		t.Fatal(err)
	}
	notice := InferenceGatewayOverrideNotice()
	if notice.RemovedIn != "v2.0.0" {
		t.Errorf("removal release = %q, want v2.0.0", notice.RemovedIn)
	}
	drop := regexp.MustCompile(`[^a-z0-9 _-]`)
	for _, line := range strings.Split(string(data), "\n") {
		heading, ok := strings.CutPrefix(line, "### ")
		if ok && strings.ReplaceAll(drop.ReplaceAllString(strings.ToLower(heading), ""), " ", "-") == notice.Anchor {
			return
		}
	}
	t.Errorf("anchor %q names no deprecations.md heading", notice.Anchor)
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
