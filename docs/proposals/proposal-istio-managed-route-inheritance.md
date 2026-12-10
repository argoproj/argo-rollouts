# Proposal: Istio header routes and mirror routes copy the configuration of the base route

Status: draft. Scope: the built-in Istio traffic router only. Date: 2026-12-09.

This proposal started from [PR #4346](https://github.com/argoproj/argo-rollouts/pull/4346).

Information about Istio behavior comes from the [Istio VirtualService reference](https://istio.io/latest/docs/reference/config/networking/virtual-service/).

## Terms

| Term | Meaning in this document |
|---|---|
| Base route | The HTTP route in the VirtualService that the Rollout uses for `setWeight`. It is the route in `istio.virtualService(s)[].routes`. |
| Managed route | The HTTP route that Argo Rollouts adds to the VirtualService for a `setHeaderRoute` step or a `setMirrorRoute` step. |
| Header route | A managed route for a `setHeaderRoute` step. |
| Mirror route | A managed route for a `setMirrorRoute` step. |
| Copy | A full copy of the base route, with all its fields. |

---

## 1. The problem

### Summary

The `setHeaderRoute` step and the `setMirrorRoute` step send some requests to the canary. For Istio, Argo Rollouts adds a new managed route to the VirtualService.

Argo Rollouts makes this managed route from zero. The managed route has only a name, the step match, and a destination. It does not have the fields of the base route. For example, it does not have the path match, the URL rewrite, the CORS policy, the timeout, or the retries.

Istio examines the HTTP routes in sequence, from the top. Istio uses the first route that matches. Argo Rollouts puts the managed routes above all the routes of the user. These are the results:

- **The incorrect workload gets the traffic.** Some workloads use one host and different paths, for example `/v1/bar` and `/v1/foo`. A request with the canary header goes to the canary of this Rollout, for all paths ([#3879](https://github.com/argoproj/argo-rollouts/issues/3879)).
- **Canary requests do not operate like stable requests.** The header route has no URL rewrite ([#3088](https://github.com/argoproj/argo-rollouts/issues/3088), [#3089](https://github.com/argoproj/argo-rollouts/issues/3089)). It also has no CORS policy ([#2895](https://github.com/argoproj/argo-rollouts/issues/2895)). Thus, the canary test does not test the production configuration.
- **Mirror routes have the same problem.** Some users have one VirtualService for ingress and one VirtualService for the mesh. Each VirtualService needs different settings ([#3155](https://github.com/argoproj/argo-rollouts/issues/3155)).
- **Users ask for a simple behavior.** The header route must be the base route plus the header ([#3953](https://github.com/argoproj/argo-rollouts/issues/3953)).
- **The problem is old.** In 2022, a user told the maintainers that a "route template" was necessary ([#2073 comment](https://github.com/argoproj/argo-rollouts/issues/2073#issuecomment-1290028766)).

Six open issues ask for the same change. The first issue is from 2023. At this time, users have two workarounds:

- They add dummy routes manually.
- They change to the Gateway API plugin.

### Issues

The data about states and upvotes (👍) is from 2026-12-09.

| Issue | Opened | State | 👍 | Steps | Request | Base route in the example |
|---|---|---|---|---|---|---|
| [#2073](https://github.com/argoproj/argo-rollouts/issues/2073) spec changes for header and mirror based routing | 2022-06 | closed | 2 | header, mirror | This issue gave the first design of `managedRoutes`. A [maintainer comment from 2022-10](https://github.com/argoproj/argo-rollouts/issues/2073#issuecomment-1290028766) records a user request for a "routeTemplateSpec". | Not applicable (design issue) |
| [#2895](https://github.com/argoproj/argo-rollouts/issues/2895) CORS settings for setHeaderRoute | 2023-07 | open | **16** | header | Keep the `corsPolicy` of the base route in the header route. | The route for `setWeight` (`canary-by-weight`) |
| [#3088](https://github.com/argoproj/argo-rollouts/issues/3088) Unable to provide URL rewrite in header route | 2023-10 | open | 0 | header | Keep the `uri` match and the `rewrite` of the base route. This issue is a duplicate of #3089. | The route for `setWeight` (`primary`) |
| [#3089](https://github.com/argoproj/argo-rollouts/issues/3089) How to provide URL rewrite in header route | 2023-10 | open | 1 | header | The same request as #3088. A maintainer wrote: *"we need someone to specify a template or reference to create the routes from"*. | The route for `setWeight` (`primary`) |
| [#3155](https://github.com/argoproj/argo-rollouts/issues/3155) Allow customising managed routes | 2023-11 | open | 6 | header **and** mirror | Add the missing fields to the managed routes. Use custom fields or a "reference" route. Each VirtualService needs different settings. The ingress VirtualService needs a path prefix and a rewrite. The mesh VirtualService does not. | The route for `setWeight` in **each** VirtualService |
| [#3879](https://github.com/argoproj/argo-rollouts/issues/3879) Add config (path and method) for setHeaderRoute | 2024-10 | open | 3 | header | Add `path` and `method` to the header match. Then the header route does not catch the traffic of other workloads on the same host. | The route for `setWeight` (path-based) |
| [#3953](https://github.com/argoproj/argo-rollouts/issues/3953) Header based routing for routes in `virtualService.routes` | 2024-11 | open | 3 | header | The header route must be the route in `routes` plus the header match. The issue shows the necessary VirtualService. Other users ask also for `corsPolicy` and `uri.prefix`. | The route for `setWeight`, with two VirtualServices (`primary`, `secondary`) |

The open issues have 29 upvotes in total. Issue #2895 (CORS) has the most upvotes.

### Common point

All issues ask for the same base route. It is the route that the Rollout uses for `setWeight`. Each VirtualService uses its own base route.

No issue asks to copy an unrelated route. No issue asks to copy the base route for some managed routes and not for other managed routes.

Argo Rollouts already uses the base route for the managed routes:

- A mirror route gets its destinations (the current stable and canary weights) from the base route.
- A header route gets its destination port from the base route.

This proposal completes this behavior.

---

## 2. Behavior of other products

| Product | Source of the copy | Option to enable | Match of the managed route |
|---|---|---|---|
| **Gateway API plugin** | The rule of the HTTPRoute in the plugin configuration | Set `useHeaderRoutes: true` on each HTTPRoute to enable header routes. The copy is then always on, since v0.18.0 ([gatewayapi #244](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/pull/244)). | The plugin copies the full rule. It changes the backends to the canary. It adds the header matches to each match. |
| **Apisix (built-in)** | The ApisixRoute and the rules of the Rollout (`apisix.route.rules`) | No option. The copy is always on. | Argo Rollouts copies the full ApisixRoute. It keeps the paths, the hosts and the plugins. It **replaces** `match.exprs` with the header expressions. |
| **Flagger (Istio)** | Flagger makes the full VirtualService from `Canary.spec.service` | No option. The copy is always on. | The A/B route has the same fields as the primary route. Its match combines `analysis.match` with `service.match`. |
| **Argo Rollouts Istio (now)** | No source. Argo Rollouts makes the route from zero. | Not applicable | The managed route has only the step matches. |

### Gateway API plugin

This Rollout configuration comes from the [header-based routing guide](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/blob/main/docs/features/header-based-routing.md) of the plugin:

```yaml
trafficRouting:
  managedRoutes:
  - name: canary-route1
  plugins:
    argoproj-labs/gatewayAPI:
      httpRoutes:
      - name: argo-rollouts-http-route
        useHeaderRoutes: true          # per-HTTPRoute boolean
      namespace: default
steps:
- setWeight: 10
- setHeaderRoute:
    name: canary-route1
    match:
    - headerName: X-Canary-start
      headerValue: {exact: ten-per-cent}
```

The guide gives this information:

- The plugin copies the managed rules from the `argo-rollouts-http-route` rule.
- The managed rules always send traffic to the canary pods.

The [v0.18.0 release notes](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/blob/main/RELEASE_NOTES.md) add this information: the header route copies all the fields of the original route. This includes timeouts, retries and filters.

This example shows the result. The user rule has a path prefix and a rewrite filter. The plugin makes this managed rule:

```yaml
- name: canary-route1
  matches:
  - path: {type: PathPrefix, value: /api}           # kept from the user rule
    headers:
    - {name: X-Canary-start, value: ten-per-cent}   # added by the step
  filters:                                          # kept from the user rule
  - type: URLRewrite
    urlRewrite: {path: {type: ReplacePrefixMatch, replacePrefixMatch: /}}
  backendRefs:
  - {name: argo-rollouts-canary-service, port: 80}
```

Two points are important for this proposal:

- The plugin uses the same form as this proposal. It uses a boolean on the route entry (`useHeaderRoutes`). The source is the route of that entry. The plugin has no field for the name of a source route.
- Sometimes an HTTPRoute has many rules for the services of the Rollout. Then the plugin makes one managed rule for each source rule (`canary-route1`, `canary-route1-1`, and more). This behavior started in [gatewayapi #213](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/pull/213). Header filters started before this in [gatewayapi #140](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/pull/140).

### Apisix (built-in to Argo Rollouts)

```yaml
trafficRouting:
  apisix:
    route:
      name: rollouts-apisix-route
      rules: [rollouts-apisix]       # the rules the Rollout manages
```

For a `setHeaderRoute` step, Argo Rollouts does these operations:

1. It makes a second ApisixRoute with the name of the managed route.
2. It copies `rollouts-apisix-route` into the new ApisixRoute. The hosts, the paths and the plugins stay the same.
3. In the rules of the list, it sets the canary to 100% and removes the stable backend.
4. It sets `match.exprs` to the header expressions.

### Flagger (Istio)

Flagger owns the VirtualService. Flagger makes the VirtualService from the `Canary` resource.

The `service` part of this example comes from the [Flagger FAQ "Istio routing"](https://github.com/fluxcd/flagger/blob/main/docs/gitbook/faq.md). We removed some fields to make it shorter. The `analysis` part comes from the [Istio A/B testing tutorial](https://github.com/fluxcd/flagger/blob/main/docs/gitbook/tutorials/istio-ab-testing.md).

```yaml
apiVersion: flagger.app/v1beta1
kind: Canary
spec:
  service:
    port: 9898
    gateways: [istio-system/public-gateway, mesh]
    hosts: [frontend.example.com]
    match:
    - uri: {prefix: /}
    rewrite: {uri: /}
    retries: {attempts: 3, perTryTimeout: 1s}
    headers:
      request:
        add: {x-some-header: "value"}
    corsPolicy:
      allowOrigin: [example.com]
      allowMethods: [GET]
  analysis:
    match:                                   # A/B testing condition
    - headers:
        user-agent: {regex: ".*Firefox.*"}
```

The FAQ shows that Flagger copies all `service` fields to the primary route of the VirtualService. These fields are `match`, `rewrite`, `retries`, `headers` and `corsPolicy`.

For A/B testing, Flagger adds a second route above the primary route. This route has the **same** fields. It sends the requests that match to the canary.

The match of this route combines each `analysis.match` with each `service.match`. The analysis headers replace the headers of `service.match`. Flagger does not merge them.

```yaml
http:
- match:                                     # A/B route
  - uri: {prefix: /}
    headers:
      user-agent: {regex: ".*Firefox.*"}
  rewrite: {uri: /}
  retries: {attempts: 3, perTryTimeout: 1s}
  corsPolicy: {allowOrigin: [example.com], allowMethods: [GET]}
  headers: {request: {add: {x-some-header: "value"}}}
  route:                                     # weights during the analysis
  - destination: {host: frontend-primary}
    weight: 0
  - destination: {host: frontend-canary}
    weight: 100
- match:                                     # everybody else
  - uri: {prefix: /}
  rewrite: {uri: /}
  # ... same fields ...
  route:
  - destination: {host: frontend-primary}
```

Flagger makes the two routes from the same `service` block. Thus, the copy occurs automatically.

The user does not change the VirtualService. The FAQ says: *"Any direct modification to the virtual service spec will be overwritten."*

### Result

All the other products copy **the routes that they already manage**. No product needs a field for the name of the source route.

The Gateway API plugin uses the same form as this proposal: a boolean on the route entry.

Only the built-in Istio router makes the managed route from zero.

---

## 3. Proposed syntax

Add one optional boolean, `inheritRoute`, to each Istio VirtualService entry. The field operates the same in `istio.virtualService` (one entry) and in `istio.virtualServices[]` (a list). The name of the field is not final.

```yaml
spec:
  strategy:
    canary:
      canaryService: cart-canary
      stableService: cart-stable
      trafficRouting:
        managedRoutes:                 # unchanged
        - name: header-route
        - name: mirror-route
        istio:
          virtualServices:
          - name: cart-ingress         # bound to the ingress gateway: prefix + rewrite + CORS
            routes: [cart-public]
            inheritRoute: true
          - name: cart-mesh            # mesh-internal: no rewrite
            routes: [primary]
            inheritRoute: true
      steps:
      - setWeight: 10
      - setHeaderRoute:                # unchanged
          name: header-route
          match:
          - headerName: x-canary
            headerValue: {exact: "true"}
      - pause: {}
```

### Rules

1. **Default value `false`.** The behavior does not change.

2. **Value `true`.**
   - In that VirtualService, each managed route starts as a full copy of the base route.
   - The base route is the route in the `routes` field of that entry. The `setWeight` step already changes this route.
   - Each VirtualService uses its own base route. This rule solves the ingress and mesh problem of #3155.

3. **Fields that Argo Rollouts sets after the copy:**
   - `name`: the name of the managed route.
   - `route`:
     - For a header route, 100% to the canary.
     - For a mirror route, the current weights. This is the same as now.
   - `mirror` and `mirrorPercentage`: only for mirror routes.
   - Argo Rollouts copies all other fields without change. Examples: `rewrite`, `corsPolicy`, `timeout`, `retries`, `headers` changes, `fault`, and new Istio fields. Argo Rollouts does not examine each field.

4. **Match:**
   - Argo Rollouts combines each match of the base route with each match of the step (AND). Flagger uses the same method.
   - Argo Rollouts merges the step headers into the `headers` map of the base match.
   - If the base route has no `match`, Argo Rollouts uses the step matches without change.
   - Some combinations are not possible in Istio. For these combinations, the reconciliation stops with a clear error message:
     - The same header with two different values. In Istio, `headers` is a map with the header name as key. Thus, it can hold only one value for each header.
     - A different `uri` or `method` in the base route and in the step.

5. **Validation (Istio only):**
   - With `inheritRoute: true`, the entry must identify exactly one HTTP route. This occurs in two conditions:
     - The `routes` field has one entry.
     - The `routes` field is empty and the VirtualService has only one route.
   - At this time, Argo Rollouts rejects more than one entry in `routes`.
   - A future change can make one managed route for each base route, like [gatewayapi #213](https://github.com/argoproj-labs/rollouts-plugin-trafficrouter-gatewayapi/pull/213).
   - A check for `redirect`, `directResponse` or `delegate` in the base route is not necessary:
     - A route in `routes` must already have the stable destination and the canary destination.
     - Istio does not let `route` and these actions occur together.

6. **No change to the lifecycle:**
   - Sequence: the managed routes stay at the top.
   - Removal: Argo Rollouts removes each managed route by its name.
   - Time: Argo Rollouts makes the managed route again each time that it reconciles the step.

### Example (from #3953)

The route of the user:

```yaml
http:
- name: primary
  match:
  - uri: {exact: /api/v2/somepath}
  corsPolicy:
    allowOrigins: [{exact: "*"}]
    allowMethods: [GET, POST]
  route:
  - destination: {host: rollouts-demo-stable, port: {number: 15372}}
    weight: 100
  - destination: {host: rollouts-demo-canary, port: {number: 15372}}
    weight: 0
```

With `inheritRoute: true`, Argo Rollouts makes this route for `setHeaderRoute`. It puts the route above `primary`:

```yaml
- name: header-route
  match:
  - uri: {exact: /api/v2/somepath}       # from primary
    headers:
      ch1: {exact: Mozilla}              # from the step
  corsPolicy:                            # from primary
    allowOrigins: [{exact: "*"}]
    allowMethods: [GET, POST]
  route:
  - destination: {host: rollouts-demo-canary, port: {number: 15372}}
    weight: 100
```

With `inheritRoute: false` (the current behavior), the same step makes a route with only `name`, `match.headers` and `route`. These are the results:

- A request with the header and a different path goes to the canary.
- The managed route has no CORS policy.

### Solution for each issue

| Issue | Request | Solution |
|---|---|---|
| [#3879](https://github.com/argoproj/argo-rollouts/issues/3879) | Keep the path and the method. Workloads on the same host must not overlap. | Argo Rollouts combines (AND) the base `match` with the step match. |
| [#2895](https://github.com/argoproj/argo-rollouts/issues/2895) | Keep the CORS policy on the header route. | Argo Rollouts copies `corsPolicy`. |
| [#3088](https://github.com/argoproj/argo-rollouts/issues/3088) / [#3089](https://github.com/argoproj/argo-rollouts/issues/3089) | Keep the URL rewrite on the header route. | Argo Rollouts copies `rewrite`. |
| [#3155](https://github.com/argoproj/argo-rollouts/issues/3155) | Header routes **and** mirror routes. Different settings for each VirtualService. | The rule applies to the two step types. Each VirtualService has its own base route. |
| [#3953](https://github.com/argoproj/argo-rollouts/issues/3953) | The header route is the route in `routes` plus the headers. | This is the definition of the field. |

---

## 4. Advantages and disadvantages

### Advantages

- **One boolean and no names.** Argo Rollouts does not find routes by name. A name cannot be incorrect. No validation across fields is necessary.
- **Many VirtualServices operate correctly.** Each entry uses its own `routes`. With one source name, that name must exist in all VirtualServices.
- **No copy of the route of a different workload.** The source is always a route of this Rollout. This is important for mirror routes, because they change the destinations to the stable and canary services of this Rollout.
- **No change to the API for all routers.** The `managedRoutes` field, the `setHeaderRoute` step and the `setMirrorRoute` step do not change. Thus, ALB, Apisix and plugins need no new validation.
- **The same model as Gateway API, Apisix and Flagger.** The form (a boolean on the route entry) is the same as `useHeaderRoutes` in the Gateway API plugin.
- **Optional.** The change has no effect on current users.

### Disadvantages

- **Only the base route can be the source.** You cannot copy a route that is not in `routes`. No issue asks for this.
- **No support at first for many base routes.** A VirtualService with many routes in `routes` cannot use the field. It can keep `inheritRoute: false`.
- **One setting for each VirtualService.** In a VirtualService, the header routes and the mirror routes all copy the base route, or none of them copy it.
- **The copy does not update automatically.** Argo Rollouts updates the copy only during the `setHeaderRoute` step or the `setMirrorRoute` step. If you change the base route after that step, the managed route does not change. The current managed routes have the same behavior.
- **Header routes also copy `mirror` and `mirrorPercentage`** if the base route has them. This agrees with "copy all fields". The documentation must tell users about this behavior.
- **The field is optional, but the other products copy always.** A change to the default value is a breaking change. It needs a separate decision.

---

## 5. Other syntax options and their problems

### 5.1 `managedRoutes[].inheritFrom: <route-name>`

```yaml
managedRoutes:
- name: header-route
  inheritFrom: primary
```

- All traffic routers use `managedRoutes`. An Istio-only field in `managedRoutes` needs validation. Without validation, ALB, Apisix and plugins ignore the field and give no error.
- One name for all VirtualServices does not operate when the VirtualServices use different route names. The getting-started example of the project has different route names ([rollout.yaml:13-19](https://github.com/argoproj/argo-rollouts/blob/73c7ff6e82acf82eeff3e522211e49c33199680b/docs/getting-started/istio/rollout.yaml#L13-L19), `primary` and `secondary`).
- The field can name any unmanaged route. This includes a route of a different workload. Argo Rollouts sets the `route` field. Thus, the traffic of that workload goes to this Rollout.

### 5.2 `virtualServices[].inheritFrom: <route-name>`

```yaml
virtualServices:
- name: cart-ingress
  routes: [cart-public]
  inheritFrom: cart-public
```

- This option operates with many VirtualServices. But usually the value is the same as `routes`.
- The option lets the user set a base route that is not the route for `setWeight`. Thus, the user can copy the route of a different workload.
- This option needs more validation. The route must exist and it must not be a managed route.
- Its only additional function is a base route that is not the route for `setWeight`. No issue asks for this function.

### 5.3 `virtualServices[].baseForManagedRoutes: [managed-route-names]`

```yaml
virtualServices:
- name: cart-ingress
  routes: [cart-public]
  baseForManagedRoutes: [header-route, mirror-route]
```

- The list contains the *targets* (the managed routes). The source is still `routes[0]`. The name of the field tells the opposite.
- The option lets the user enable the copy for each managed route. No issue asks for this.
- The option needs validation across fields. Each name must exist in `managedRoutes`.

### 5.4 One boolean for all VirtualServices: `istio.inheritRoutes: true`

- This option is simpler. One boolean applies to all VirtualServices.
- But the user cannot disable the copy for one VirtualService. This is necessary while Argo Rollouts rejects VirtualServices with many base routes (rule 5 in section 3). The option also does not let the user mix settings.

### 5.5 A boolean on each step: `setHeaderRoute.inherit: true`, `setMirrorRoute.inherit: true`

- This option changes step types that all routers use, for an Istio-only behavior.
- It still needs one source for each VirtualService. Thus, it does not solve the problem of this proposal.

### 5.6 Explicit fields or a route template in the Rollout

```yaml
setHeaderRoute:
  name: header-route
  match: [...]
  path: {prefix: /api}       # or rewrite:, corsPolicy:, timeout:, ...
# or: managedRoutes[].template: <full Istio HTTPRoute>
```

- **Too many fields.** Each Istio function (CORS, rewrite, retries, fault, and more) needs its own field and its own PR.
- The Rollout CRD gets a copy of the Istio schema. This copy is always older than the latest Istio release.
- In #3155, the ingress VirtualService and the mesh VirtualService need different values. Thus, each VirtualService needs its own template. The template then repeats the configuration of the VirtualService.
- This is option 1 of [#3155](https://github.com/argoproj/argo-rollouts/issues/3155) and the "routeTemplateSpec" idea from 2022. The reference-route option exists to prevent this problem.

### 5.7 Always copy (change the default value)

- This option agrees with Gateway API, Apisix and Flagger. It needs no field.
- It is a **breaking change**. Every current header route on a base route with a `match` gets a smaller match immediately. Some teams use the current behavior: the header operates on all paths of the host. For these teams, the canary traffic stops.
- A future major version can examine this option again, after users have used the optional field.

### 5.8 An Istio traffic router plugin

This option moves Istio, or a new "Istio v2", into an external plugin. The Gateway API plugin is an example of this method. The user enables the plugin in `trafficRouting.plugins`.

At this time, there is no maintained Istio router plugin.

---

## Question to the community

This proposal supports one scenario: a managed route copies all fields of its base route. The managed route then adds the step match.

**Is this scenario sufficient for your use case? Or do you need a different scenario?**

Please tell us about your use case if it needs a different behavior. Examples:

- You copy only some fields of the base route.
- You copy from a route that is not the route for `setWeight`.
- You use different base routes for different managed routes in the same VirtualService.
- You use a VirtualService with many routes in `routes`.

Please add your reply to the GitHub issue for this proposal. Include an example VirtualService and an example Rollout.
