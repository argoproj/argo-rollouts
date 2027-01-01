/*
Copyright 2027 The Argoproj Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package validation

import (
	"fmt"
	"strings"
	"testing"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
	"github.com/argoproj/argo-rollouts/utils/pointer"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestValidateRolloutStrategyCanaryExperimentTemplateWeightRange(t *testing.T) {
	for _, weight := range []int32{-10, 150} {
		t.Run(fmt.Sprint(weight), func(t *testing.T) {
			rollout := &v1alpha1.Rollout{
				Spec: v1alpha1.RolloutSpec{
					Strategy: v1alpha1.RolloutStrategy{
						Canary: &v1alpha1.CanaryStrategy{
							TrafficRouting: &v1alpha1.RolloutTrafficRouting{},
							Steps: []v1alpha1.CanaryStep{
								{
									Experiment: &v1alpha1.RolloutExperimentStep{
										Templates: []v1alpha1.ExperimentTemplate{
											{Name: "experiment", Weight: pointer.Int32Ptr(weight)},
										},
									},
								},
							},
						},
					},
				},
			}
			allErrs := ValidateRolloutStrategyCanary(rollout, field.NewPath("spec"))
			want := fmt.Sprintf(InvalidExperimentTemplateWeightMessage, 100)
			found := false
			for _, err := range allErrs {
				if strings.Contains(err.Detail, want) {
					found = true
				}
			}
			if !found {
				t.Fatalf("expected error containing %q, got %v", want, allErrs)
			}
		})
	}
}
