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
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"aicr.run/pkg/deprecation"
	"aicr.run/pkg/errors"
	"aicr.run/pkg/errors/errorstest"
	"aicr.run/pkg/recipe"
	"aicr.run/pkg/recipe/providertest"
	"aicr.run/pkg/serializer"
	"gopkg.in/yaml.v3"
)

func declareInferenceGateway(fields map[string]any) map[string]any {
	return map[string]any{recipe.InferenceGatewayOverrideKey: fields}
}

func TestResolveInferenceGatewayProfile(t *testing.T) {
	agentgateway := InferenceGatewayProfile{
		Component: "agentgateway", GatewayClass: "agentgateway", GatewayName: "inference-gateway",
		Namespace: "agentgateway-system", Probe: GatewayProbeServiceEndpoints,
	}
	exampleDeclared := recipe.ComponentRef{
		Name: "example-gateway", Namespace: "example-gateway-system",
		InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class", DataPlane: "gateway-address"},
	}
	example := InferenceGatewayProfile{
		Component: "example-gateway", GatewayClass: "example-gateway-class", GatewayName: "inference-gateway",
		Namespace: "example-gateway-system", Probe: GatewayProbeGatewayAddress,
	}

	tests := []struct {
		name    string
		refs    []recipe.ComponentRef
		want    *InferenceGatewayProfile
		wantErr string
	}{
		{name: "no refs"},
		{name: "no gateway component", refs: []recipe.ComponentRef{{Name: "gpu-operator"}}},
		{name: "built-in agentgateway", refs: []recipe.ComponentRef{{Name: "agentgateway"}}, want: &agentgateway},
		{
			name: "built-in takes the resolved ref namespace",
			refs: []recipe.ComponentRef{{Name: "agentgateway", Namespace: "gw-system"}},
			want: func() *InferenceGatewayProfile { p := agentgateway; p.Namespace = "gw-system"; return &p }(),
		},
		{
			name: "disabled built-in is not a gateway",
			refs: []recipe.ComponentRef{{Name: "agentgateway", Overrides: map[string]any{"enabled": false}}},
		},
		{
			name: "declared gateway with the address probe",
			refs: []recipe.ComponentRef{exampleDeclared},
			want: &example,
		},
		{
			name: "declaration renames the Gateway object",
			refs: []recipe.ComponentRef{{
				Name: "edge", Namespace: "edge-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "edge-class", Gateway: "edge-gateway"},
			}},
			want: &InferenceGatewayProfile{
				Component: "edge", GatewayClass: "edge-class", GatewayName: "edge-gateway",
				Namespace: "edge-system", Probe: GatewayProbeServiceEndpoints,
			},
		},
		{
			// What a recipe resolved against the embedded registry carries.
			name: "agentgateway with its registry declaration",
			refs: []recipe.ComponentRef{{
				Name: "agentgateway", Namespace: "agentgateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{
					GatewayClass: "agentgateway", Gateway: "inference-gateway", DataPlane: "service-endpoints",
				},
			}},
			want: &agentgateway,
		},
		{
			name: "declaration on agentgateway changes one field",
			refs: []recipe.ComponentRef{{
				Name: "agentgateway", InferenceGateway: &recipe.InferenceGatewayConfig{Gateway: "edge-gateway"},
			}},
			want: func() *InferenceGatewayProfile { p := agentgateway; p.GatewayName = "edge-gateway"; return &p }(),
		},
		{
			name: "declaration without gatewayClass",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{DataPlane: "gateway-address"},
			}},
			wantErr: "declares inferenceGateway without gatewayClass",
		},
		{
			name: "declaration with an unknown dataPlane",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class", DataPlane: "tcp-dial"},
			}},
			wantErr: `: inferenceGateway.dataPlane "tcp-dial" is not one of`,
		},
		{
			name: "declaration with a gateway name that would read as a kubectl flag",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class", Gateway: "--server=http://attacker:8080"},
			}},
			wantErr: `: inferenceGateway.gateway "--server=http://attacker:8080" is not a valid Kubernetes name`,
		},
		{
			name: "declaration without a resolved namespace",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class"},
			}},
			wantErr: "no resolved namespace",
		},
		{
			name: "override declares a gateway",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "dataPlane": "gateway-address"}),
			}},
			want: &example,
		},
		{
			// A recipe written for v1.3.0 that overrides agentgateway's class
			// now also carries the registry's declaration.
			name: "override fields replace the declaration's",
			refs: []recipe.ComponentRef{{
				Name: "agentgateway", Namespace: "agentgateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{
					GatewayClass: "agentgateway", Gateway: "edge-gateway", DataPlane: "service-endpoints",
				},
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "agentgateway-v2"}),
			}},
			want: func() *InferenceGatewayProfile {
				p := agentgateway
				p.GatewayClass, p.GatewayName = "agentgateway-v2", "edge-gateway"
				return &p
			}(),
		},
		{
			name: "an invalid name is reported at the declaration that set it",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class", Gateway: "-edge"},
				Overrides:        declareInferenceGateway(map[string]any{"gatewayClass": "other-class"}),
			}},
			wantErr: `: inferenceGateway.gateway "-edge" is not a valid Kubernetes name`,
		},
		{
			name: "declared gateway renames the Gateway object",
			refs: []recipe.ComponentRef{{
				Name: "edge", Namespace: "edge-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "edge-class", "gateway": "edge-gateway"}),
			}},
			want: &InferenceGatewayProfile{
				Component: "edge", GatewayClass: "edge-class", GatewayName: "edge-gateway",
				Namespace: "edge-system", Probe: GatewayProbeServiceEndpoints,
			},
		},
		{
			name: "override on a built-in changes its class",
			refs: []recipe.ComponentRef{{
				Name: "agentgateway", Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "agentgateway-v2"}),
			}},
			want: func() *InferenceGatewayProfile { p := agentgateway; p.GatewayClass = "agentgateway-v2"; return &p }(),
		},
		{
			name: "declared without gatewayClass",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"dataPlane": "gateway-address"}),
			}},
			wantErr: "without gatewayClass",
		},
		{
			name: "declared without a resolved namespace",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class"}),
			}},
			wantErr: "no resolved namespace",
		},
		{
			name: "empty gateway name",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "gateway": ""}),
			}},
			wantErr: "overrides.inferenceGateway.gateway may not be empty",
		},
		{
			name: "empty gateway class on a built-in",
			refs: []recipe.ComponentRef{{
				Name: "agentgateway", Overrides: declareInferenceGateway(map[string]any{"gatewayClass": ""}),
			}},
			wantErr: "overrides.inferenceGateway.gatewayClass may not be empty",
		},
		{
			// The evidence collector passes the name to kubectl as a bare
			// argument, where a leading dash reads as a flag.
			name: "gateway name that would read as a kubectl flag",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "gateway": "--server=http://attacker:8080"}),
			}},
			wantErr: `overrides.inferenceGateway.gateway "--server=http://attacker:8080" is not a valid Kubernetes name`,
		},
		{
			name: "gateway name with a newline",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "gateway": "pool-vip\nother"}),
			}},
			wantErr: "is not a valid Kubernetes name",
		},
		{
			name: "gateway class that would read as a kubectl flag",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "-kubeconfig=/tmp/x"}),
			}},
			wantErr: `overrides.inferenceGateway.gatewayClass "-kubeconfig=/tmp/x" is not a valid Kubernetes name`,
		},
		{
			name:    "namespace that is not a DNS-1123 label",
			refs:    []recipe.ComponentRef{{Name: "agentgateway", Namespace: "-n=kube-system"}},
			wantErr: `namespace "-n=kube-system" is not a valid Kubernetes name`,
		},
		{
			name: "unknown dataPlane probe",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "dataPlane": "tcp-dial"}),
			}},
			wantErr: "is not one of",
		},
		{
			name: "unknown key",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class", "port": "80"}),
			}},
			wantErr: "unknown overrides.inferenceGateway key",
		},
		{
			name: "unknown keys are reported in a stable order",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: map[string]any{recipe.InferenceGatewayOverrideKey: map[string]any{
					"gatewayClass": "example-gateway-class", "zeta": "x", "alpha": "y",
				}},
			}},
			wantErr: `unknown overrides.inferenceGateway key "alpha"`,
		},
		{
			// A chart's own values may use a key that resembles the
			// declaration; they are not a claim to be the gateway.
			name: "a chart value with a similar name is not a declaration",
			refs: []recipe.ComponentRef{
				{Name: "third-party", Namespace: "third-party", Overrides: map[string]any{
					"inference-gateway": map[string]any{"enabled": true},
					"inference_gateway": "on",
					"InferenceGateway":  map[string]any{"gatewayClass": "its-own-setting"},
				}},
			},
		},
		{
			name: "a chart value with a similar name beside the gateway",
			refs: []recipe.ComponentRef{exampleDeclared, {
				Name: "third-party", Namespace: "third-party",
				Overrides: map[string]any{"inference_gateway": map[string]any{"enabled": true}},
			}},
			want: &example,
		},
		{
			name: "declaration is not a mapping",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: map[string]any{recipe.InferenceGatewayOverrideKey: "yes"},
			}},
			wantErr: "must be a mapping",
		},
		{
			name: "field is not a string",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: declareInferenceGateway(map[string]any{"gatewayClass": 3}),
			}},
			wantErr: "must be a string",
		},
		{
			name:    "two enabled gateways",
			refs:    []recipe.ComponentRef{{Name: "agentgateway"}, exampleDeclared},
			wantErr: "more than one inference gateway component [agentgateway, example-gateway]",
		},
		{
			name: "a disabled second gateway does not collide",
			refs: []recipe.ComponentRef{{Name: "agentgateway"}, {
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: map[string]any{
					"enabled":                          false,
					recipe.InferenceGatewayOverrideKey: map[string]any{"gatewayClass": "example-gateway-class"},
				},
			}},
			want: &agentgateway,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, found, err := ResolveInferenceGatewayProfile(tt.refs)
			if tt.wantErr != "" {
				if err == nil {
					t.Fatalf("expected error containing %q, got nil (profile %+v)", tt.wantErr, got)
				}
				if !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("error %q does not contain %q", err.Error(), tt.wantErr)
				}
				errorstest.WantReportedCode(t, err, errors.ErrCodeInvalidRequest)
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if found != (tt.want != nil) {
				t.Fatalf("found = %v, profile %+v, want %+v", found, got, tt.want)
			}
			if found && got != *tt.want {
				t.Errorf("got %+v, want %+v", got, *tt.want)
			}
		})
	}
}

func TestInferenceGatewayProfile_IsProxyName(t *testing.T) {
	tests := []struct {
		name    string
		gateway string
		in      string
		want    bool
	}{
		{"exact proxy name", "inference-gateway", "inference-gateway", true},
		{"proxy with suffix", "inference-gateway", "inference-gateway-proxy", true},
		{"controller-manager excluded", "inference-gateway", "inference-gateway-controller-manager", false},
		{"webhook excluded", "inference-gateway", "inference-gateway-webhook", false},
		{"metrics excluded", "inference-gateway", "inference-gateway-metrics", false},
		{"gateway named after a marker matches itself", "metrics-gateway", "metrics-gateway", true},
		{"gateway named after a marker matches its proxy suffix", "metrics-gateway", "metrics-gateway-proxy", true},
		{"gateway named after a marker still excludes its control plane", "metrics-gateway", "metrics-gateway-metrics", false},
		{"unrelated name without the prefix", "inference-gateway", "agentgateway-controller-manager", false},
		{"substring inside another word is not a match", "gw", "legacy-gw-ingress", false},
		{"short name matches only itself or its own suffixes", "gw", "gw-proxy", true},
		{"short name is not a prefix without the dash", "api", "apiserver", false},
		{"renamed gateway matches its own name", "edge-gateway", "edge-gateway-proxy", true},
		{"renamed gateway ignores the conventional name", "edge-gateway", "inference-gateway", false},
		{"empty name", "inference-gateway", "", false},
		{"empty gateway name matches nothing", "", "inference-gateway", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := InferenceGatewayProfile{GatewayName: tt.gateway}
			if got := p.IsProxyName(tt.in); got != tt.want {
				t.Errorf("IsProxyName(%q) with gateway %q = %v, want %v", tt.in, tt.gateway, got, tt.want)
			}
		})
	}
}

func TestDefaultInferenceGatewayProfile(t *testing.T) {
	got := DefaultInferenceGatewayProfile()
	if got.Component != "agentgateway" || got.Namespace != "agentgateway-system" ||
		got.GatewayName != DefaultInferenceGatewayName || got.Probe != GatewayProbeServiceEndpoints {

		t.Errorf("unexpected default profile %+v", got)
	}
	// The default is a copy: mutating it must not change what the next caller sees.
	got.Namespace = "elsewhere"
	if DefaultInferenceGatewayProfile().Namespace != "agentgateway-system" {
		t.Error("DefaultInferenceGatewayProfile returned shared state")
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

func TestResolveInferenceGatewayProfile_OverrideDeprecation(t *testing.T) {
	override := declareInferenceGateway(map[string]any{"gatewayClass": "example-gateway-class"})
	tests := []struct {
		name       string
		refs       []recipe.ComponentRef
		wantNotice bool
	}{
		{
			name: "registry declaration",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "example-gateway-class"},
			}},
		},
		{name: "built-in without a declaration", refs: []recipe.ComponentRef{{Name: "agentgateway"}}},
		{
			name:       "override",
			refs:       []recipe.ComponentRef{{Name: "example-gateway", Namespace: "example-gateway-system", Overrides: override}},
			wantNotice: true,
		},
		{
			name: "override beside a declaration",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system", Overrides: override,
				InferenceGateway: &recipe.InferenceGatewayConfig{GatewayClass: "registry-class"},
			}},
			wantNotice: true,
		},
		{
			name: "override on a disabled component",
			refs: []recipe.ComponentRef{{
				Name: "example-gateway", Namespace: "example-gateway-system",
				Overrides: map[string]any{"enabled": false, recipe.InferenceGatewayOverrideKey: override[recipe.InferenceGatewayOverrideKey]},
			}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notices := captureDeprecationNotices(t)
			if _, _, err := ResolveInferenceGatewayProfile(tt.refs); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if !tt.wantNotice {
				if len(*notices) != 0 {
					t.Errorf("notices = %+v, want none", *notices)
				}
				return
			}
			if len(*notices) != 1 || (*notices)[0] != recipe.InferenceGatewayOverrideNotice() {
				t.Errorf("notices = %+v, want one %+v", *notices, recipe.InferenceGatewayOverrideNotice())
			}
		})
	}
}

// A ref without a declaration falls back to the built-in profile, so the
// built-in and the embedded registry entry must describe the same gateway.
func TestBuiltinInferenceGatewayMatchesRegistry(t *testing.T) {
	registry, err := recipe.GetComponentRegistry()
	if err != nil {
		t.Fatalf("GetComponentRegistry() error = %v", err)
	}
	for name, builtin := range builtinInferenceGatewayProfiles {
		config := registry.Get(name)
		if config == nil || config.InferenceGateway == nil {
			t.Errorf("registry entry %q declares no inferenceGateway", name)
			continue
		}
		ref := recipe.ComponentRef{Name: name}
		ref.ApplyRegistryDefaults(config)
		got, found, err := ResolveInferenceGatewayProfile([]recipe.ComponentRef{ref})
		if err != nil || !found {
			t.Errorf("%s: found = %v, error = %v", name, found, err)
			continue
		}
		if got != builtin {
			t.Errorf("%s: registry declares %+v, built-in fallback is %+v", name, got, builtin)
		}
		declared := *config.InferenceGateway
		if declared.GatewayClass != builtin.GatewayClass || declared.Gateway != builtin.GatewayName ||
			declared.DataPlane != string(builtin.Probe) {

			t.Errorf("%s: registry inferenceGateway = %+v, want every field of the built-in %+v", name, declared, builtin)
		}
	}
}

// inferenceGatewayAfterRoundTrip resolves the gateway from the validation
// input a validator Job reads for result: the recipe is written and read back
// in format, as a saved recipe is, then written as EnsureDataConfigMaps writes
// it and read as the validators read it.
func inferenceGatewayAfterRoundTrip(t *testing.T, result *recipe.RecipeResult, format serializer.Format) (InferenceGatewayProfile, bool) {
	t.Helper()
	var saved bytes.Buffer
	if err := serializer.NewWriter(format, &saved).Serialize(context.Background(), result); err != nil {
		t.Fatalf("serialize recipe: %v", err)
	}
	loaded, err := recipe.DecodeRecipeResult(saved.Bytes(), format)
	if err != nil {
		t.Fatalf("DecodeRecipeResult: %v", err)
	}
	input, err := yaml.Marshal(ToValidationInput(loaded))
	if err != nil {
		t.Fatalf("marshal validation input: %v", err)
	}
	path := filepath.Join(t.TempDir(), "validation.yaml")
	if err = os.WriteFile(path, input, 0o600); err != nil {
		t.Fatal(err)
	}
	read, err := serializer.FromFile[ValidationInput](path)
	if err != nil {
		t.Fatalf("read validation input: %v", err)
	}
	profile, found, err := ResolveInferenceGatewayProfile(read.ComponentRefs)
	if err != nil {
		t.Fatalf("ResolveInferenceGatewayProfile: %v", err)
	}
	return profile, found
}

func TestInferenceGatewayDeclarationSurvivesRoundTrip(t *testing.T) {
	const (
		registry = `apiVersion: aicr.run/v1beta1
kind: ComponentRegistry
components:
  - name: example-gateway
    displayName: example-gateway
    class: ops
    inferenceGateway:
      gatewayClass: example-gateway-class
      gateway: edge-gateway
      dataPlane: gateway-address
    helm:
      defaultRepository: https://charts.example.com
      defaultChart: example-gateway
      defaultVersion: v1.0.0
      defaultNamespace: example-gateway-system
`
		mixin = `kind: RecipeMixin
apiVersion: aicr.run/v1beta1
metadata:
  name: platform-inference
spec:
  componentRefs:
    - name: gateway-api-crds
      type: Helm
      manifestFiles:
        - components/agentgateway-crds/manifests/gateway-api-crds.yaml
        - components/agentgateway-crds/manifests/inference-extension-crds.yaml

    - name: example-gateway
      type: Helm
      dependencyRefs:
        - gateway-api-crds
        - cert-manager
`
	)
	external, err := recipe.NewLayeredDataProvider(recipe.NewEmbeddedDataProvider(recipe.GetEmbeddedFS(), ""),
		recipe.LayeredProviderConfig{ExternalDir: providertest.WriteDir(t, map[string][]byte{
			recipe.RegistryFileName:          []byte(registry),
			"mixins/platform-inference.yaml": []byte(mixin),
		})})
	if err != nil {
		t.Fatalf("NewLayeredDataProvider: %v", err)
	}
	t.Cleanup(func() { recipe.EvictCachedRegistry(external) })

	tests := []struct {
		name    string
		builder *recipe.Builder
		want    InferenceGatewayProfile
	}{
		{
			name:    "agentgateway from the embedded registry",
			builder: recipe.NewBuilder(),
			want:    DefaultInferenceGatewayProfile(),
		},
		{
			name:    "a new component from an external registry",
			builder: recipe.NewBuilder(recipe.WithDataProvider(external)),
			want: InferenceGatewayProfile{
				Component: "example-gateway", GatewayClass: "example-gateway-class", GatewayName: "edge-gateway",
				Namespace: "example-gateway-system", Probe: GatewayProbeGatewayAddress,
			},
		},
	}
	for _, tt := range tests {
		for _, format := range []serializer.Format{serializer.FormatYAML, serializer.FormatJSON} {
			t.Run(tt.name+"/"+string(format), func(t *testing.T) {
				notices := captureDeprecationNotices(t)
				result, err := tt.builder.BuildFromCriteria(context.Background(),
					&recipe.Criteria{Service: recipe.CriteriaServiceEKS, Intent: recipe.CriteriaIntentInference})
				if err != nil {
					t.Fatalf("BuildFromCriteria() error = %v", err)
				}
				ref := result.GetComponentRef(tt.want.Component)
				if ref == nil || ref.InferenceGateway == nil {
					t.Fatalf("%s ref = %+v, want it to carry the registry's inferenceGateway", tt.want.Component, ref)
				}
				got, found := inferenceGatewayAfterRoundTrip(t, result, format)
				if !found || got != tt.want {
					t.Errorf("profile = %+v (found %v), want %+v", got, found, tt.want)
				}
				if len(*notices) != 0 {
					t.Errorf("notices = %+v, want none for a registry declaration", *notices)
				}
			})
		}
	}
}
