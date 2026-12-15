package ingress

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/argoproj/argo-rollouts/pkg/apis/rollouts/v1alpha1"
)

var (
	// These mirror ingress-nginx's annotation validators (BasicCharsRegex and IsValidRegex) for
	// canary-by-header, canary-by-header-value and canary-by-header-pattern, which are enforced when
	// ingress-nginx runs with annotation validation enabled.
	nginxHeaderBasicCharsPattern = regexp.MustCompile(`^[/\-\._~a-zA-Z0-9:]*$`)
	nginxHeaderRegexCharsPattern = regexp.MustCompile(`^[/\-\._~a-zA-Z0-9:^$\[\](){}*+?|&=\\]*$`)
	// nginxHeaderNamePattern is the intersection of BasicCharsRegex and the RFC 9110 field-name token charset.
	nginxHeaderNamePattern = regexp.MustCompile(`^[\-\._~a-zA-Z0-9]+$`)
)

// NginxManagesHeaderRoutes reports whether setHeaderRoute steps are implemented by the NGINX traffic router.
// When another header-capable router (Istio, ALB, APISIX or a plugin) is also configured, header routing keeps
// being handled by that router alone so existing mixed-provider rollouts are unaffected.
func NginxManagesHeaderRoutes(tr *v1alpha1.RolloutTrafficRouting) bool {
	return tr != nil && tr.Nginx != nil && tr.Istio == nil && tr.ALB == nil && tr.Apisix == nil && len(tr.Plugins) == 0
}

// IsNginxCanaryHeaderAnnotation reports whether k is a canary-by-header, canary-by-header-value or
// canary-by-header-pattern annotation under any prefix.
func IsNginxCanaryHeaderAnnotation(k string) bool {
	return strings.HasSuffix(k, "/canary-by-header") ||
		strings.HasSuffix(k, "/canary-by-header-value") ||
		strings.HasSuffix(k, "/canary-by-header-pattern")
}

func nginxHeaderMatchValue(value *v1alpha1.StringMatch) string {
	switch {
	case value.Exact != "":
		return value.Exact
	case value.Regex != "":
		return value.Regex
	default:
		return value.Prefix
	}
}

// NginxHeaderMatchPattern returns the canary-by-header-pattern value for a regex or prefix match, or
// "" for an exact match.
func NginxHeaderMatchPattern(value *v1alpha1.StringMatch) string {
	switch {
	case value.Exact != "":
		return ""
	case value.Regex != "":
		return value.Regex
	default:
		return "^" + regexp.QuoteMeta(value.Prefix)
	}
}

// ValidateNginxHeaderMatch checks that a setHeaderRoute match can be represented faithfully by ingress-nginx
// canary-by-header* annotations: allowed character set, no leading/trailing whitespace (ingress-nginx trims
// annotation values), and valid regex syntax.
func ValidateNginxHeaderMatch(match v1alpha1.HeaderRoutingMatch) error {
	if !nginxHeaderNamePattern.MatchString(match.HeaderName) {
		return fmt.Errorf("headerName %q must be a non-empty HTTP header name using only a-zA-Z0-9 - . _ ~", match.HeaderName)
	}
	value := match.HeaderValue
	if value == nil || value.Exact+value.Regex+value.Prefix == "" {
		return fmt.Errorf("headerValue must specify exactly one of exact, regex or prefix")
	}
	raw := nginxHeaderMatchValue(value)
	if strings.TrimSpace(raw) != raw {
		return fmt.Errorf("header value %q must not have leading or trailing whitespace (ingress-nginx trims annotation values)", raw)
	}
	if value.Exact != "" {
		if !nginxHeaderBasicCharsPattern.MatchString(value.Exact) {
			return fmt.Errorf("exact value %q may only contain a-zA-Z0-9 / - . _ ~ : (ingress-nginx canary-by-header-value)", value.Exact)
		}
		return nil
	}
	pattern := NginxHeaderMatchPattern(value)
	if !nginxHeaderRegexCharsPattern.MatchString(pattern) {
		return fmt.Errorf("pattern %q contains characters not allowed by ingress-nginx canary-by-header-pattern", pattern)
	}
	if _, err := regexp.Compile(pattern); err != nil {
		return fmt.Errorf("regex %q is invalid: %w", pattern, err)
	}
	return nil
}
