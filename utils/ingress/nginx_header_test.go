package ingress

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

func TestValidateNginxHeaderMatch(t *testing.T) {
	for _, tc := range []struct {
		name  string
		match v1alpha1.HeaderRoutingMatch
		valid bool
	}{
		{"exact", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{Exact: "alice-01"}}, true},
		{"regex", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{Regex: ".*(00|01)$"}}, true},
		{"prefix", v1alpha1.HeaderRoutingMatch{HeaderName: "Authorization", HeaderValue: &v1alpha1.StringMatch{Prefix: "Bearer_"}}, true},
		{"header name with slash is not an HTTP field name", v1alpha1.HeaderRoutingMatch{HeaderName: "X/Test", HeaderValue: &v1alpha1.StringMatch{Exact: "a"}}, false},
		{"empty header name", v1alpha1.HeaderRoutingMatch{HeaderValue: &v1alpha1.StringMatch{Exact: "a"}}, false},
		{"nil value", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User"}, false},
		{"empty value", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{}}, false},
		{"exact with @ rejected by ingress-nginx", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{Exact: "alice@example.com"}}, false},
		{"exact with leading space", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{Exact: " alice"}}, false},
		{"prefix with trailing space trimmed by ingress-nginx", v1alpha1.HeaderRoutingMatch{HeaderName: "Authorization", HeaderValue: &v1alpha1.StringMatch{Prefix: "Bearer "}}, false},
		{"malformed regex", v1alpha1.HeaderRoutingMatch{HeaderName: "X-User", HeaderValue: &v1alpha1.StringMatch{Regex: "["}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateNginxHeaderMatch(tc.match)
			if tc.valid {
				assert.NoError(t, err)
			} else {
				assert.Error(t, err)
			}
		})
	}
}

func TestNginxHeaderMatchPattern(t *testing.T) {
	assert.Equal(t, "", NginxHeaderMatchPattern(&v1alpha1.StringMatch{Exact: "a"}))
	assert.Equal(t, ".*00$", NginxHeaderMatchPattern(&v1alpha1.StringMatch{Regex: ".*00$"}))
	re := regexp.MustCompile(NginxHeaderMatchPattern(&v1alpha1.StringMatch{Prefix: "Bearer_"}))
	assert.True(t, re.MatchString("Bearer_token"))
	assert.False(t, re.MatchString("BearerToken"))
}

func TestIsNginxCanaryHeaderAnnotation(t *testing.T) {
	assert.True(t, IsNginxCanaryHeaderAnnotation("nginx.ingress.kubernetes.io/canary-by-header"))
	assert.True(t, IsNginxCanaryHeaderAnnotation("custom.io/canary-by-header-pattern"))
	assert.False(t, IsNginxCanaryHeaderAnnotation("nginx.ingress.kubernetes.io/canary-by-cookie"))
	assert.False(t, IsNginxCanaryHeaderAnnotation("example.com/owner"))
}

func TestNginxManagesHeaderRoutes(t *testing.T) {
	nginx := &v1alpha1.NginxTrafficRouting{StableIngress: "stable"}
	assert.False(t, NginxManagesHeaderRoutes(nil))
	assert.True(t, NginxManagesHeaderRoutes(&v1alpha1.RolloutTrafficRouting{Nginx: nginx}))
	assert.True(t, NginxManagesHeaderRoutes(&v1alpha1.RolloutTrafficRouting{Nginx: nginx, SMI: &v1alpha1.SMITrafficRouting{}}))
	assert.False(t, NginxManagesHeaderRoutes(&v1alpha1.RolloutTrafficRouting{Nginx: nginx, Istio: &v1alpha1.IstioTrafficRouting{}}))
	assert.False(t, NginxManagesHeaderRoutes(&v1alpha1.RolloutTrafficRouting{Istio: &v1alpha1.IstioTrafficRouting{}}))
}
