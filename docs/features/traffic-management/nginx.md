# Nginx

The [Nginx Ingress Controller](https://kubernetes.github.io/ingress-nginx/) enables traffic management through one or more Ingress objects to configure an Nginx deployment that routes traffic directly to pods. Each Nginx Ingress contains multiple annotations that modify the behavior of the Nginx Deployment. For traffic management between different versions of an application, the Nginx Ingress controller provides the capability to split traffic by introducing a second Ingress object (referred to as the canary Ingress) with some special annotations. You can read more about these canary annotations on the official [canary annotations documentation page](https://kubernetes.github.io/ingress-nginx/user-guide/nginx-configuration/annotations/#canary). The canary Ingress ignores any other non-canary nginx annotations. Instead, it leverages the annotation settings from the primary Ingress.

The Rollout controller will always set the following two annotations on the canary Ingress (using your configured or the default `nginx.ingress.kubernetes.io` prefix):

- `canary: true` to indicate that this is the canary Ingress
- `canary-weight: <num>` to indicate what percentage of traffic to send to the canary. If all traffic is routed to the stable Service, this is set to `0`

You can provide additional annotations to add to the canary Ingress via the `additionalIngressAnnotations` or `canaryIngressAnnotations` field to enable features like routing by header or cookie.
While the former offers the possibility of reusing a common, injectable nginx annotation prefix, the latter allows defining custom full annotations of any group, which may be relevant for other, independent mechanisms, such as a third-party metrics scraper or some other infrastructure integration.


## Integration with Argo Rollouts
There are a couple of required fields in a Rollout to send split traffic between versions using Nginx. Below is an example of a Rollout with those fields:

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Rollout
spec:
  ...
  strategy:
    canary:
      canaryService: canary-service  # required
      stableService: stable-service  # required
      trafficRouting:
        nginx:
          # Either stableIngress or stableIngresses must be configured, but not both.
          stableIngress: primary-ingress
          stableIngresses:
            - primary-ingress
            - secondary-ingress
            - tertiary-ingress
          annotationPrefix: customingress.nginx.ingress.kubernetes.io # optional
          additionalIngressAnnotations:   # optional
            canary-by-header: X-Canary
            canary-by-header-value: iwantsit
          canaryIngressAnnotations:     # optional
            my-custom-annotation.mygroup.com/key: value
```

The stable Ingress field is a reference to an Ingress in the same namespace of the Rollout. The Rollout requires the primary Ingress routes traffic to the stable Service. The Rollout checks that condition by confirming the Ingress has a backend that matches the Rollout's stableService.

The controller routes traffic to the canary Service by creating a second Ingress with the canary annotations. As the Rollout progresses through the Canary steps, the controller updates the canary Ingress's canary annotations to reflect the desired state of the Rollout enabling traffic splitting between two different versions.

Since the Nginx Ingress controller allows users to configure the annotation prefix used by the Ingress controller, Rollouts can specify the optional `annotationPrefix` field. The canary Ingress uses that prefix instead of the default `nginx.ingress.kubernetes.io` if the field set.

If full annotations, [as defined in the Kubernetes docs](https://kubernetes.io/docs/concepts/overview/working-with-objects/annotations/#syntax-and-character-set), perhaps from different groups, need to be declared instead, the `canaryIngressAnnotations` field can be used, which accepts a similar key-value structure, but performs no prefix injection.
Note that, in case of collision with `additionalIngressAnnotations`, the value under `canaryIngressAnnotations` prevails.

## Using Argo Rollouts with multiple NGINX ingress controllers per service
Starting with v1.5, argo rollouts supports multiple Nginx ingress controllers pointing at one service with canary deployments. If only one ingress controller is needed, utilize the existing key `stableIngress`. If multiple ingress controllers are needed (e.g., separating internal vs external traffic), use the key `stableIngresses` instead. It takes an array of string values that are the names of the ingress controllers. Canary steps are applied identically across all ingress controllers.


## Using Argo Rollouts with custom NGINX ingress controller names
As a default, the Argo Rollouts controller only operates on ingresses with the `kubernetes.io/ingress.class` annotation or `spec.ingressClassName` set to `nginx`. A user can configure the controller to operate on Ingresses with different class name by specifying the `--nginx-ingress-classes` flag. A user can list the `--nginx-ingress-classes` flag multiple times if the Argo Rollouts controller should operate on multiple values. This solves the case where a cluster has multiple Ingress controllers operating on different class values.

If the user would like the controller to operate on any Ingress without the `kubernetes.io/ingress.class` annotation or `spec.ingressClassName`, a user should add the following `--nginx-ingress-classes ''`.

## Header-Based Routing

Argo Rollouts supports dynamically setting, updating, and removing header-based routing rules on the managed canary Ingress across canary steps via `setHeaderRoute` (requires an Ingress controller supporting the `canary-by-header-value` / `canary-by-header-pattern` annotations). When another header-capable traffic router (Istio, ALB, APISIX or a plugin) is configured together with NGINX, `setHeaderRoute` keeps being handled by that router only.

Declare the route name in `trafficRouting.managedRoutes`, then reference it in `steps`:

- `headerValue.exact` sets `canary-by-header` and `canary-by-header-value`.
- `headerValue.regex` sets `canary-by-header` and `canary-by-header-pattern`.
- `headerValue.prefix` sets `canary-by-header` and `canary-by-header-pattern` as an anchored regex (`^<prefix>`).

Because NGINX Ingress allows only a single canary Ingress per stable Ingress:

- At most **one** header match rule can be active at a time. Setting a new `setHeaderRoute` replaces the previously active managed rule (emitting a warning event if the route name changes).
- Omitting `match` removes the managed rule with the matching route `name`, and all managed header routes are cleaned up automatically when the rollout completes, is promoted fully, or is aborted.
- Do **not** also set `canary-by-header`, `canary-by-header-value`, or `canary-by-header-pattern` (under any annotation prefix) in `additionalIngressAnnotations` or `canaryIngressAnnotations` when using `setHeaderRoute` (rejected by validation), because `ingress-nginx` gives `canary-by-header-value` precedence over `canary-by-header-pattern`.
- Header names must be valid HTTP header names using only `a-zA-Z0-9 - . _ ~`. `exact` values must contain only characters accepted by `ingress-nginx`'s `canary-by-header-value` validator (`a-zA-Z0-9 / - . _ ~ :`), and `regex`/`prefix` values must satisfy `ingress-nginx`'s `canary-by-header-pattern` character whitelist. Leading/trailing whitespace is rejected because `ingress-nginx` trims annotation values.
- `ingress-nginx` evaluates `canary-by-header-pattern` as an **unanchored PCRE regular expression** (unlike Istio's full-match RE2 semantics), so `"abc"` matches any header value containing `"abc"`; use `^...$` anchors when an exact or suffix match is intended. `regex` values are also checked with Go's RE2 parser, so use syntax common to RE2 and PCRE (for example, no lookarounds or backreferences).

!!! note "Scale the canary before setting a header route"
    Always scale up the canary (e.g. with `setCanaryScale`) **before** the first `setHeaderRoute` step. `setCanaryScale` waits until the canary pods are available before advancing, whereas `setHeaderRoute` completes immediately; while the canary has zero available replicas, the controller removes managed routes to avoid sending traffic to an empty Service.

```yaml
strategy:
  canary:
    canaryService: my-app-canary
    stableService: my-app
    trafficRouting:
      managedRoutes:
        - name: user-bucket
      nginx:
        stableIngress: my-app
    steps:
      # Scale up canary and wait for pods to become available first
      - setCanaryScale:
          replicas: 2
      # Route only internal users + a deterministic 2% user bucket to canary (weight stays 0)
      - setHeaderRoute:
          name: user-bucket
          match:
            - headerName: x-user-hash
              headerValue:
                regex: "^(internal-user|.*(00|01))$"
      - pause: { duration: 15m }
      # Expand to 10% of users
      - setHeaderRoute:
          name: user-bucket
          match:
            - headerName: x-user-hash
              headerValue:
                regex: "^(internal-user|.*0[0-9])$"
      - pause: { duration: 15m }
      # Remove the header route and switch to weight-based routing
      - setHeaderRoute:
          name: user-bucket
      # Let canary replicas follow the traffic weight again
      - setCanaryScale:
          matchTrafficWeight: true
      - setWeight: 50
      - pause: { duration: 15m }
      - setWeight: 100
```
