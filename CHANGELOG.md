
<a name="v1.11.0"></a>
## [v1.11.0](https://github.com/argoproj/argo-rollouts/compare/v1.11.0-rc1...v1.11.0) (2026-12-08)

### Ci

* run the PR title check on pull_request, not pull_request_target (cherry-pick [#5252](https://github.com/argoproj/argo-rollouts/issues/5252) for 1.11) ([#5254](https://github.com/argoproj/argo-rollouts/issues/5254))

### Fix

* **controller:** patch ReplicaSet scale and ephemeral metadata instead of Update. Refs [#5227](https://github.com/argoproj/argo-rollouts/issues/5227) (cherry-pick [#5230](https://github.com/argoproj/argo-rollouts/issues/5230) for 1.11) ([#5276](https://github.com/argoproj/argo-rollouts/issues/5276))
* **controller:** clear canary traffic weights after switching to blueGreen. Fixes [#4223](https://github.com/argoproj/argo-rollouts/issues/4223) (cherry-pick [#5189](https://github.com/argoproj/argo-rollouts/issues/5189) for 1.11) ([#5238](https://github.com/argoproj/argo-rollouts/issues/5238))
* **controller:** honor self-service notification flag in event recorder. Fixes [#4865](https://github.com/argoproj/argo-rollouts/issues/4865) (cherry-pick [#4920](https://github.com/argoproj/argo-rollouts/issues/4920) for 1.11) ([#5220](https://github.com/argoproj/argo-rollouts/issues/5220))
* **deps:** bump indirect golang.org/x/net and otel/trace for CVE fixes. Fixes [#5249](https://github.com/argoproj/argo-rollouts/issues/5249) (cherry-pick [#5257](https://github.com/argoproj/argo-rollouts/issues/5257) for 1.11) ([#5268](https://github.com/argoproj/argo-rollouts/issues/5268))


<a name="v1.11.0-rc1"></a>
## [v1.11.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.10.2...v1.11.0-rc1) (2026-11-04)

### Build

* **cli:** protoc support osx-aarch_64 binary ([#4374](https://github.com/argoproj/argo-rollouts/issues/4374))

### Chore

* improving wording for the error ([#3299](https://github.com/argoproj/argo-rollouts/issues/3299))
* sync OWNERS for membership Sep 2026 ([#5014](https://github.com/argoproj/argo-rollouts/issues/5014))
* Add Affirm to users.md ([#5025](https://github.com/argoproj/argo-rollouts/issues/5025))
* bump golang to 1.26.10 ([#5156](https://github.com/argoproj/argo-rollouts/issues/5156))
* rename variable to clarify the logic ([#1443](https://github.com/argoproj/argo-rollouts/issues/1443))
* **deps:** bump actions/download-artifact from 8.0.1 to 8.0.2 ([#5093](https://github.com/argoproj/argo-rollouts/issues/5093))
* **deps:** bump actions/create-github-app-token from 3.2.0 to 3.3.0 ([#5113](https://github.com/argoproj/argo-rollouts/issues/5113))
* **deps:** bump docker/login-action from 4.6.0 to 4.7.0 ([#5135](https://github.com/argoproj/argo-rollouts/issues/5135))
* **deps:** bump github/codeql-action from 4.38.2 to 4.39.0 in the codeql group across 1 directory ([#5091](https://github.com/argoproj/argo-rollouts/issues/5091))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.95.1 to 2.96.2 ([#5119](https://github.com/argoproj/argo-rollouts/issues/5119))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#5094](https://github.com/argoproj/argo-rollouts/issues/5094))
* **deps:** bump golang.org/x/sync from 0.23.0 to 0.24.0 in the golang-x group ([#5095](https://github.com/argoproj/argo-rollouts/issues/5095))
* **deps:** bump github.com/prometheus/common from 0.70.0 to 0.72.0 ([#5077](https://github.com/argoproj/argo-rollouts/issues/5077))
* **deps:** bump github.com/aws/smithy-go from 1.28.1 to 1.28.4 ([#5097](https://github.com/argoproj/argo-rollouts/issues/5097))
* **deps:** bump actions/setup-node from 7.0.0 to 7.1.0 ([#5092](https://github.com/argoproj/argo-rollouts/issues/5092))
* **deps:** bump github/codeql-action from 4.38.0 to 4.38.2 in the codeql group across 1 directory ([#5050](https://github.com/argoproj/argo-rollouts/issues/5050))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.93.1 to 2.95.1 ([#5060](https://github.com/argoproj/argo-rollouts/issues/5060))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#5061](https://github.com/argoproj/argo-rollouts/issues/5061))
* **deps:** bump google.golang.org/grpc from 1.83.2 to 1.84.0 ([#5049](https://github.com/argoproj/argo-rollouts/issues/5049))
* **deps:** bump docker/setup-qemu-action from 4.3.0 to 4.4.0 ([#5046](https://github.com/argoproj/argo-rollouts/issues/5046))
* **deps:** bump docker/build-push-action from 7.3.0 to 7.4.0 ([#5043](https://github.com/argoproj/argo-rollouts/issues/5043))
* **deps:** bump docker/setup-buildx-action from 4.3.0 to 4.4.1 ([#5051](https://github.com/argoproj/argo-rollouts/issues/5051))
* **deps:** bump codecov/codecov-action from 7.0.0 to 7.1.0 ([#5039](https://github.com/argoproj/argo-rollouts/issues/5039))
* **deps:** bump github.com/prometheus/client_model from 0.6.2 to 0.6.3 ([#5015](https://github.com/argoproj/argo-rollouts/issues/5015))
* **deps:** bump google.golang.org/grpc from 1.84.0 to 1.85.0 ([#5154](https://github.com/argoproj/argo-rollouts/issues/5154))
* **deps:** bump github.com/prometheus/common from 0.72.0 to 0.73.1 ([#5153](https://github.com/argoproj/argo-rollouts/issues/5153))
* **deps:** bump softprops/action-gh-release from 3.0.2 to 3.0.3 ([#5004](https://github.com/argoproj/argo-rollouts/issues/5004))
* **deps:** bump the aws-sdk-v2 group with 4 updates ([#5033](https://github.com/argoproj/argo-rollouts/issues/5033))
* **deps:** bump github/codeql-action from 4.37.9 to 4.38.0 in the codeql group ([#5032](https://github.com/argoproj/argo-rollouts/issues/5032))
* **deps:** bump the golang-x group across 1 directory with 2 updates ([#5027](https://github.com/argoproj/argo-rollouts/issues/5027))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.96.2 to 2.97.5 ([#5152](https://github.com/argoproj/argo-rollouts/issues/5152))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#5024](https://github.com/argoproj/argo-rollouts/issues/5024))
* **deps:** bump pnpm/action-setup from 6.0.10 to 6.1.0 ([#5023](https://github.com/argoproj/argo-rollouts/issues/5023))
* **deps:** bump docker/setup-qemu-action from 4.2.0 to 4.3.0 ([#5017](https://github.com/argoproj/argo-rollouts/issues/5017))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#4965](https://github.com/argoproj/argo-rollouts/issues/4965))
* **deps:** bump codecov/codecov-action from 7.1.0 to 7.1.1 ([#5053](https://github.com/argoproj/argo-rollouts/issues/5053))
* **deps:** bump github.com/bombsimon/logrusr/v4 from 4.1.0 to 4.2.0 ([#5005](https://github.com/argoproj/argo-rollouts/issues/5005))
* **deps:** bump github.com/sirupsen/logrus from 1.10.0 to 1.10.2 ([#5001](https://github.com/argoproj/argo-rollouts/issues/5001))
* **deps:** bump github/codeql-action from 4.37.7 to 4.37.9 in the codeql group across 1 directory ([#4992](https://github.com/argoproj/argo-rollouts/issues/4992))
* **deps:** bump google.golang.org/grpc from 1.83.0 to 1.83.2 ([#5002](https://github.com/argoproj/argo-rollouts/issues/5002))
* **deps:** bump github.com/aws/smithy-go from 1.27.8 to 1.28.1 ([#5003](https://github.com/argoproj/argo-rollouts/issues/5003))
* **deps:** bump docker/setup-buildx-action from 4.2.0 to 4.3.0 ([#4985](https://github.com/argoproj/argo-rollouts/issues/4985))
* **deps:** bump pnpm/action-setup from 6.0.9 to 6.0.10 ([#4954](https://github.com/argoproj/argo-rollouts/issues/4954))
* **deps:** bump github.com/stretchr/testify from 1.11.1 to 1.12.1 ([#4986](https://github.com/argoproj/argo-rollouts/issues/4986))
* **deps:** bump github.com/aws/smithy-go from 1.27.6 to 1.27.8 ([#4981](https://github.com/argoproj/argo-rollouts/issues/4981))
* **deps:** bump github/codeql-action from 4.37.4 to 4.37.7 in the codeql group across 1 directory ([#4953](https://github.com/argoproj/argo-rollouts/issues/4953))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.91.0 to 2.93.1 ([#4978](https://github.com/argoproj/argo-rollouts/issues/4978))
* **deps:** bump github.com/sirupsen/logrus from 1.9.4 to 1.10.0 ([#4979](https://github.com/argoproj/argo-rollouts/issues/4979))
* **deps:** bump google.golang.org/protobuf from 1.36.11 to 1.36.12 ([#4977](https://github.com/argoproj/argo-rollouts/issues/4977))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#4946](https://github.com/argoproj/argo-rollouts/issues/4946))
* **deps:** bump google.golang.org/grpc from 1.82.1 to 1.83.0 ([#4941](https://github.com/argoproj/argo-rollouts/issues/4941))
* **deps:** bump github/codeql-action from 4 to 4.37.4 in the codeql group ([#4945](https://github.com/argoproj/argo-rollouts/issues/4945))
* **deps:** bump github.com/hashicorp/go-plugin from 1.7.0 to 1.8.0 ([#4877](https://github.com/argoproj/argo-rollouts/issues/4877))
* **deps:** bump the aws-sdk-v2 group across 1 directory with 4 updates ([#4942](https://github.com/argoproj/argo-rollouts/issues/4942))
* **deps:** bump docker/login-action from 4.5.0 to 4.6.0 ([#4933](https://github.com/argoproj/argo-rollouts/issues/4933))
* **deps:** bump actions/stale from 10 to 11 ([#4928](https://github.com/argoproj/argo-rollouts/issues/4928))
* **deps:** bump docker/login-action from 4.4.0 to 4.5.0 ([#4918](https://github.com/argoproj/argo-rollouts/issues/4918))
* **deps:** bump sigstore/cosign-installer from 4.0.0 to 4.1.2 ([#4911](https://github.com/argoproj/argo-rollouts/issues/4911))
* **deps:** bump docker/setup-buildx-action from 3.11.1 to 4.2.0 ([#4902](https://github.com/argoproj/argo-rollouts/issues/4902))
* **deps:** bump actions/download-artifact from 6.0.0 to 8.0.1 ([#4901](https://github.com/argoproj/argo-rollouts/issues/4901))
* **deps:** bump actions/checkout from 6 to 7 ([#4881](https://github.com/argoproj/argo-rollouts/issues/4881))
* **deps:** bump actions/setup-go from 6.2.0 to 7.0.0 ([#4874](https://github.com/argoproj/argo-rollouts/issues/4874))
* **deps:** bump softprops/action-gh-release from 2.4.2 to 3.0.2 ([#4857](https://github.com/argoproj/argo-rollouts/issues/4857))
* **deps:** bump the aws-sdk-v2 group with 4 updates ([#4903](https://github.com/argoproj/argo-rollouts/issues/4903))
* **deps:** bump docker/metadata-action from 5 to 6 ([#4883](https://github.com/argoproj/argo-rollouts/issues/4883))
* **deps:** bump peter-evans/create-pull-request from 7 to 8 ([#4893](https://github.com/argoproj/argo-rollouts/issues/4893))
* **deps:** bump github.com/aws/smithy-go from 1.27.3 to 1.27.4 ([#4887](https://github.com/argoproj/argo-rollouts/issues/4887))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.54.9 to 1.57.0 in the aws-sdk-v2 group across 1 directory ([#4884](https://github.com/argoproj/argo-rollouts/issues/4884))
* **deps:** bump docker/setup-qemu-action from 3.7.0 to 4.2.0 ([#4882](https://github.com/argoproj/argo-rollouts/issues/4882))
* **deps:** bump golang.org/x/sync from 0.21.0 to 0.22.0 in the golang-x group across 1 directory ([#4885](https://github.com/argoproj/argo-rollouts/issues/4885))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.82.0 to 2.91.0 ([#4878](https://github.com/argoproj/argo-rollouts/issues/4878))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.55.2 to 1.63.1 ([#4676](https://github.com/argoproj/argo-rollouts/issues/4676))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.81.0 to 2.82.0 ([#4675](https://github.com/argoproj/argo-rollouts/issues/4675))
* **deps:** bump actions/cache from 5 to 6 ([#4872](https://github.com/argoproj/argo-rollouts/issues/4872))
* **deps:** bump google.golang.org/grpc from 1.80.0 to 1.82.1 ([#4876](https://github.com/argoproj/argo-rollouts/issues/4876))
* **deps:** bump pnpm/action-setup from 5.0.0 to 6.0.9 ([#4871](https://github.com/argoproj/argo-rollouts/issues/4871))
* **deps:** bump docker/login-action from 3.6.0 to 4.4.0 ([#4873](https://github.com/argoproj/argo-rollouts/issues/4873))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.32.12 to 1.32.30 ([#4875](https://github.com/argoproj/argo-rollouts/issues/4875))
* **deps:** bump go.opentelemetry.io/otel from 1.39.0 to 1.41.0 ([#4861](https://github.com/argoproj/argo-rollouts/issues/4861))
* **deps:** bump github.com/sirupsen/logrus from 1.9.3 to 1.9.4 ([#4661](https://github.com/argoproj/argo-rollouts/issues/4661))
* **deps:** bump codecov/codecov-action from 5.5.1 to 7.0.0 ([#4859](https://github.com/argoproj/argo-rollouts/issues/4859))
* **deps:** bump docker/build-push-action from 6.18.0 to 7.3.0 ([#4858](https://github.com/argoproj/argo-rollouts/issues/4858))
* **deps:** bump actions/upload-artifact from 6 to 7 ([#4856](https://github.com/argoproj/argo-rollouts/issues/4856))
* **deps:** bump github.com/expr-lang/expr from 1.17.7 to 1.17.8 ([#4663](https://github.com/argoproj/argo-rollouts/issues/4663))
* **deps:** bump github.com/spf13/cobra from 1.9.1 to 1.10.2 ([#4662](https://github.com/argoproj/argo-rollouts/issues/4662))
* **deps:** bump golangci/golangci-lint-action from 8 to 9 ([#4531](https://github.com/argoproj/argo-rollouts/issues/4531))

### Ci

* Also run unit/dashboard tests in ci ([#5035](https://github.com/argoproj/argo-rollouts/issues/5035))
* Use K8s 1.37 in e2e tests ([#5041](https://github.com/argoproj/argo-rollouts/issues/5041))
* Pass DCO change in changelog PR ([#4897](https://github.com/argoproj/argo-rollouts/issues/4897))
* Align dependabot with Argo CD config ([#4880](https://github.com/argoproj/argo-rollouts/issues/4880))
* Use a composite result for e2e tests ([#4843](https://github.com/argoproj/argo-rollouts/issues/4843))

### Docs

* correct resources instead of sources ([#4316](https://github.com/argoproj/argo-rollouts/issues/4316))
* add Argyle to USERS.md ([#5167](https://github.com/argoproj/argo-rollouts/issues/5167))
* fix contributor setup commands ([#5150](https://github.com/argoproj/argo-rollouts/issues/5150))
* fix dead Sigstore and SMI TrafficSplit links ([#5147](https://github.com/argoproj/argo-rollouts/issues/5147))
* Add Inter&Co to USERS.md ([#5141](https://github.com/argoproj/argo-rollouts/issues/5141))
* correct default canary surge and unavailability percentages ([#5127](https://github.com/argoproj/argo-rollouts/issues/5127))
* Add Mollie to USERS.md ([#5126](https://github.com/argoproj/argo-rollouts/issues/5126))
* Update Changelog ([#5101](https://github.com/argoproj/argo-rollouts/issues/5101))
* reconcile metrics histogram buckets proposal ([#5084](https://github.com/argoproj/argo-rollouts/issues/5084))
* fix broken controller-installation anchor in getting-started and apisix ([#5064](https://github.com/argoproj/argo-rollouts/issues/5064))
* fix getting-started/istio/multipleVirtualsvc.yaml ([#2215](https://github.com/argoproj/argo-rollouts/issues/2215))
* Update installation.md ([#2265](https://github.com/argoproj/argo-rollouts/issues/2265))
* Update Changelog (automated) ([#5168](https://github.com/argoproj/argo-rollouts/issues/5168))
* fix description for canaryService and stableService ([#1762](https://github.com/argoproj/argo-rollouts/issues/1762))
* centralize MAINTAINERS via argoproj/.project ([#5029](https://github.com/argoproj/argo-rollouts/issues/5029))
* add SignalFx metric plugin to available plugins ([#5011](https://github.com/argoproj/argo-rollouts/issues/5011))
* clarify header based routing support ([#5008](https://github.com/argoproj/argo-rollouts/issues/5008))
* clarify plugin status as beta instead of alpha ([#5009](https://github.com/argoproj/argo-rollouts/issues/5009))
* Update Changelog for 1.10.0 ([#4995](https://github.com/argoproj/argo-rollouts/issues/4995))
* fix typo configuraiton -> configuration ([#4999](https://github.com/argoproj/argo-rollouts/issues/4999))
* explained haproxy support ([#4949](https://github.com/argoproj/argo-rollouts/issues/4949))
* add security policy to display it in GitHub "Security and quality" tab ([#4802](https://github.com/argoproj/argo-rollouts/issues/4802))
* Update Changelog ([#4555](https://github.com/argoproj/argo-rollouts/issues/4555))
* **analysis:** add rollouts-plugin-metric-instana to plugin list ([#4948](https://github.com/argoproj/argo-rollouts/issues/4948))
* **metricprovider:** adjust admonition ordered list and remove unnecessary snippet ([#4511](https://github.com/argoproj/argo-rollouts/issues/4511))

### Feat

* Add optional namespace support for secretKeyRef in Analysis argument ([#4648](https://github.com/argoproj/argo-rollouts/issues/4648))
* rollout total duration tracking ([#4774](https://github.com/argoproj/argo-rollouts/issues/4774))
* **metricprovider:** Add Google Managed Prometheus auth ([#4275](https://github.com/argoproj/argo-rollouts/issues/4275))
* **metricprovider:** Add Google authentication in the prometheus provider ([#3352](https://github.com/argoproj/argo-rollouts/issues/3352)) ([#5012](https://github.com/argoproj/argo-rollouts/issues/5012))
* **metricprovider:** support per-metric accountId override for New Relic ([#5031](https://github.com/argoproj/argo-rollouts/issues/5031))
* **metricprovider:** Add basic authentication in the prometheus provider. Fixes [#4385](https://github.com/argoproj/argo-rollouts/issues/4385) ([#4401](https://github.com/argoproj/argo-rollouts/issues/4401))

### Fix

* reject maxTrafficWeight below 1 ([#4924](https://github.com/argoproj/argo-rollouts/issues/4924))
* include notification context in template vars ([#5132](https://github.com/argoproj/argo-rollouts/issues/5132))
* "AnalysisTemplate has metrics which runs indefinitely" - Error without a value for count ([#1931](https://github.com/argoproj/argo-rollouts/issues/1931))
* fix slice init length ([#3868](https://github.com/argoproj/argo-rollouts/issues/3868))
* guard empty Values in injected anti-affinity check ([#4832](https://github.com/argoproj/argo-rollouts/issues/4832))
* avoid int32 overflow when maxTrafficWeight is large ([#4923](https://github.com/argoproj/argo-rollouts/issues/4923))
* create dist/ before downloading the swagger-codegen jar ([#5038](https://github.com/argoproj/argo-rollouts/issues/5038))
* uprade pnpm for sbom ([#4821](https://github.com/argoproj/argo-rollouts/issues/4821))
* **cli:** avoid send on closed channel panic in status watch. Fixes [#4372](https://github.com/argoproj/argo-rollouts/issues/4372) ([#5056](https://github.com/argoproj/argo-rollouts/issues/5056))
* **controller:** shift abort traffic to stable before canary scale-do… ([#4900](https://github.com/argoproj/argo-rollouts/issues/4900))
* **controller:** prevent panic when notifications write Unstructured … ([#4844](https://github.com/argoproj/argo-rollouts/issues/4844))
* **controller:** Downgrade log level for unconfigured notification triggers. Fixes [#3459](https://github.com/argoproj/argo-rollouts/issues/3459) ([#4833](https://github.com/argoproj/argo-rollouts/issues/4833))
* **controller:** skip unnecessary ephemeral metadata pod listing ([#4951](https://github.com/argoproj/argo-rollouts/issues/4951))
* **controller:** select namespace-support notification controller via self-service flag ([#4851](https://github.com/argoproj/argo-rollouts/issues/4851))
* **controller:** log the underlying error when newRolloutContext returns nil ([#4850](https://github.com/argoproj/argo-rollouts/issues/4850))
* **controller:** deepcopy ALB status updates. Fixes [#3673](https://github.com/argoproj/argo-rollouts/issues/3673), [#4184](https://github.com/argoproj/argo-rollouts/issues/4184) ([#4780](https://github.com/argoproj/argo-rollouts/issues/4780))
* **controller:** allow Bidirectional mountPropagation on privileged containers. Fixes [#3130](https://github.com/argoproj/argo-rollouts/issues/3130) ([#4789](https://github.com/argoproj/argo-rollouts/issues/4789))
* **controller:** sync desired-replicas annotation during abort scale-… ([#4919](https://github.com/argoproj/argo-rollouts/issues/4919))
* **dashboard:** namespace autocomplete doesn't filter by input. Fixes [#3408](https://github.com/argoproj/argo-rollouts/issues/3408) ([#5076](https://github.com/argoproj/argo-rollouts/issues/5076))
* **dashboard:** prevent rollout mutation APIs from hanging. Fixes [#4956](https://github.com/argoproj/argo-rollouts/issues/4956) ([#4957](https://github.com/argoproj/argo-rollouts/issues/4957))
* **dashboard:** handle empty Rollouts list ([#4889](https://github.com/argoproj/argo-rollouts/issues/4889))
* **experiments:** add API fallback when ReplicaSet lister is stale on AlreadyExists ([#4842](https://github.com/argoproj/argo-rollouts/issues/4842)) ([#4855](https://github.com/argoproj/argo-rollouts/issues/4855))
* **metricprovider:** parse grouped Datadog queries (by {tag}) instead of crashing. Fixes [#4276](https://github.com/argoproj/argo-rollouts/issues/4276) ([#4746](https://github.com/argoproj/argo-rollouts/issues/4746))
* **trafficrouting:** remove all experiment destinations from Istio VirtualService on completion ([#4831](https://github.com/argoproj/argo-rollouts/issues/4831))
* **trafficrouting:** repair APISIX managed route permissions and guide. Fixes [#4185](https://github.com/argoproj/argo-rollouts/issues/4185) ([#4934](https://github.com/argoproj/argo-rollouts/issues/4934))

### Refactor

* **controller:** move canary and blue-green reconcile onto a stage pipeline ([#5079](https://github.com/argoproj/argo-rollouts/issues/5079))

### Test

* do not hit the Github API in flaky test ([#5158](https://github.com/argoproj/argo-rollouts/issues/5158))
* make sure the cloudwatch test never asks for credentials ([#5069](https://github.com/argoproj/argo-rollouts/issues/5069))
* Promclient fix mock ([#4914](https://github.com/argoproj/argo-rollouts/issues/4914))
* fixed flaky test close channel ([#4908](https://github.com/argoproj/argo-rollouts/issues/4908))
* fix flaky unit test TestListWithWatch ([#4905](https://github.com/argoproj/argo-rollouts/issues/4905))

### BREAKING CHANGE


the kubectl argo rollouts dashboard command and the bundled
argo-rollouts-dashboard Deployment now bind to 127.0.0.1 by default instead of
0.0.0.0. Deployments that expose the dashboard via a Kubernetes Service must set
--address 0.0.0.0 explicitly.

Web metric provider now evaluates successCondition and
failureCondition for empty and non-JSON response bodies instead of always
returning Successful. Users who relied on the previous behavior (conditions
ignored for non-JSON/empty bodies) must update their AnalysisTemplates.


<a name="v1.10.2"></a>
## [v1.10.2](https://github.com/argoproj/argo-rollouts/compare/v1.10.1...v1.10.2) (2026-11-03)

### Chore

* bump golang to 1.26.10 (cherry-pick [#5156](https://github.com/argoproj/argo-rollouts/issues/5156) for 1.10) ([#5161](https://github.com/argoproj/argo-rollouts/issues/5161))

### Ci

* Use a composite result for e2e tests (cherry-pick [#4843](https://github.com/argoproj/argo-rollouts/issues/4843) for 1.10) ([#5164](https://github.com/argoproj/argo-rollouts/issues/5164))

### Test

* do not hit the Github API in flaky test (cherry-pick [#5158](https://github.com/argoproj/argo-rollouts/issues/5158) for 1.10) ([#5163](https://github.com/argoproj/argo-rollouts/issues/5163))


<a name="v1.10.1"></a>
## [v1.10.1](https://github.com/argoproj/argo-rollouts/compare/v1.10.0...v1.10.1) (2026-10-12)

### Fix

* **controller:** allow Bidirectional mountPropagation on privileged containers. Fixes [#3130](https://github.com/argoproj/argo-rollouts/issues/3130) (cherry-pick [#4789](https://github.com/argoproj/argo-rollouts/issues/4789) for 1.10) ([#5028](https://github.com/argoproj/argo-rollouts/issues/5028))

### BREAKING CHANGE


the kubectl argo rollouts dashboard command and the bundled
argo-rollouts-dashboard Deployment now bind to 127.0.0.1 by default instead of
0.0.0.0. Deployments that expose the dashboard via a Kubernetes Service must set
--address 0.0.0.0 explicitly.



* docs: write versions in documentation about address argument

Updated warning to important note and clarified dashboard binding behavior for affected versions

---------


<a name="v1.10.0"></a>
## [v1.10.0](https://github.com/argoproj/argo-rollouts/compare/v1.10.0-rc1...v1.10.0) (2026-08-05)

### Fix

* guard empty Values in injected anti-affinity check (cherry-pick [#4832](https://github.com/argoproj/argo-rollouts/issues/4832) for 1.10) ([#4917](https://github.com/argoproj/argo-rollouts/issues/4917))
* uprade pnpm for sbom (cherry-pick [#4821](https://github.com/argoproj/argo-rollouts/issues/4821) for 1.10) ([#4830](https://github.com/argoproj/argo-rollouts/issues/4830))
* **controller:** skip unnecessary ephemeral metadata pod listing (cherry-pick [#4951](https://github.com/argoproj/argo-rollouts/issues/4951) for 1.10) ([#4952](https://github.com/argoproj/argo-rollouts/issues/4952))
* **controller:** sync desired-replicas annotation during abort scale-… ([#4919](https://github.com/argoproj/argo-rollouts/issues/4919))
* **controller:** log the underlying error when newRolloutContext returns nil (cherry-pick [#4850](https://github.com/argoproj/argo-rollouts/issues/4850) for 1.10) ([#4906](https://github.com/argoproj/argo-rollouts/issues/4906))
* **controller:** select namespace-support notification controller via self-service flag (cherry-pick [#4851](https://github.com/argoproj/argo-rollouts/issues/4851) for 1.10) ([#4866](https://github.com/argoproj/argo-rollouts/issues/4866))
* **controller:** Downgrade log level for unconfigured notification triggers. Fixes [#3459](https://github.com/argoproj/argo-rollouts/issues/3459) (cherry-pick [#4833](https://github.com/argoproj/argo-rollouts/issues/4833) for 1.10) ([#4849](https://github.com/argoproj/argo-rollouts/issues/4849))
* **controller:** prevent panic when notifications write Unstructured … (cherry-pick [#4844](https://github.com/argoproj/argo-rollouts/issues/4844) for 1.10) ([#4846](https://github.com/argoproj/argo-rollouts/issues/4846))
* **controller:** deepcopy ALB status updates. Fixes [#3673](https://github.com/argoproj/argo-rollouts/issues/3673), [#4184](https://github.com/argoproj/argo-rollouts/issues/4184) (cherry-pick [#4780](https://github.com/argoproj/argo-rollouts/issues/4780) for 1.10) ([#4916](https://github.com/argoproj/argo-rollouts/issues/4916))
* **experiments:** add API fallback when ReplicaSet lister is stale on AlreadyExists ([#4842](https://github.com/argoproj/argo-rollouts/issues/4842)) (cherry-pick [#4855](https://github.com/argoproj/argo-rollouts/issues/4855) for 1.10) ([#4870](https://github.com/argoproj/argo-rollouts/issues/4870))

### Test

* fixed flaky test close channel (cherry-pick [#4908](https://github.com/argoproj/argo-rollouts/issues/4908) for 1.10) ([#4909](https://github.com/argoproj/argo-rollouts/issues/4909))
* fix flaky unit test TestListWithWatch (cherry-pick [#4905](https://github.com/argoproj/argo-rollouts/issues/4905) for 1.10) ([#4907](https://github.com/argoproj/argo-rollouts/issues/4907))


<a name="v1.10.0-rc1"></a>
## [v1.10.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.9.3...v1.10.0-rc1) (2026-06-30)

### Build

* skip full CI for documentation only changes ([#4737](https://github.com/argoproj/argo-rollouts/issues/4737))
* Parameterized build system for company forks ([#4605](https://github.com/argoproj/argo-rollouts/issues/4605))
* Stop rendering gh-pages ([#4583](https://github.com/argoproj/argo-rollouts/issues/4583))

### Chore

* Address CVE-2026-35469 ([#4814](https://github.com/argoproj/argo-rollouts/issues/4814))
* switch to *bool for clusterScope ([#4551](https://github.com/argoproj/argo-rollouts/issues/4551))
* update notification engine ([#4715](https://github.com/argoproj/argo-rollouts/issues/4715))
* don't use httpbin.org it's flaky ([#4554](https://github.com/argoproj/argo-rollouts/issues/4554))
* add OneSignal to USERS.md ([#4765](https://github.com/argoproj/argo-rollouts/issues/4765))
* add Code owners similar to Argo CD ([#4628](https://github.com/argoproj/argo-rollouts/issues/4628))
* Migrate to pnpm ([#4699](https://github.com/argoproj/argo-rollouts/issues/4699)) ([#4712](https://github.com/argoproj/argo-rollouts/issues/4712))
* update `expr` version from `v1.16.9` to `v1.17.7` ([#4588](https://github.com/argoproj/argo-rollouts/issues/4588))
* update USERS.md to remove duplicates and fix numbering ([#4620](https://github.com/argoproj/argo-rollouts/issues/4620))
* support team workflows and Nats.io for notifications ([#4625](https://github.com/argoproj/argo-rollouts/issues/4625))
* **deps:** bump actions/cache from 4 to 5 ([#4622](https://github.com/argoproj/argo-rollouts/issues/4622))
* **deps:** bump golang to 1.26 ([#4638](https://github.com/argoproj/argo-rollouts/issues/4638))
* **deps:** update debian11 to debian12 ([#4652](https://github.com/argoproj/argo-rollouts/issues/4652))
* **deps:** bump actions/upload-artifact from 5 to 6 ([#4601](https://github.com/argoproj/argo-rollouts/issues/4601))
* **deps:** update dependencies to latest ([#4659](https://github.com/argoproj/argo-rollouts/issues/4659))
* **deps:** bump actions/setup-go from 6.0.0 to 6.1.0 ([#4549](https://github.com/argoproj/argo-rollouts/issues/4549))
* **deps:** update google.golang.org/grpc. Fixes [#4667](https://github.com/argoproj/argo-rollouts/issues/4667) ([#4686](https://github.com/argoproj/argo-rollouts/issues/4686))
* **deps:** bump actions/checkout from 5 to 6 ([#4550](https://github.com/argoproj/argo-rollouts/issues/4550))
* **deps:** migrate to go.yaml.in/yaml/v2 ([#4683](https://github.com/argoproj/argo-rollouts/issues/4683))
* **deps:** update dependencies for cves ([#4801](https://github.com/argoproj/argo-rollouts/issues/4801))
* **deps:** bump softprops/action-gh-release from 2.4.1 to 2.4.2 ([#4530](https://github.com/argoproj/argo-rollouts/issues/4530))
* **deps:** bump docker/setup-qemu-action from 3.6.0 to 3.7.0 ([#4525](https://github.com/argoproj/argo-rollouts/issues/4525))

### Ci

* skip checks for documentation PR ([#4816](https://github.com/argoproj/argo-rollouts/issues/4816))
* Bring Cherry pick functionality from Argo CD ([#4797](https://github.com/argoproj/argo-rollouts/issues/4797))
* Speedup test timing with effective caching part 2 ([#4714](https://github.com/argoproj/argo-rollouts/issues/4714))
* upload unit and e2e coverage separately with Codecov flags ([#4761](https://github.com/argoproj/argo-rollouts/issues/4761))
* Speedup Go build timing with effective caching ([#4702](https://github.com/argoproj/argo-rollouts/issues/4702))
* pin pr-check version ([#4685](https://github.com/argoproj/argo-rollouts/issues/4685))
* Speed up ci by ignoring codeql for docs only change ([#4641](https://github.com/argoproj/argo-rollouts/issues/4641))
* pin k3s version to avoid breakage of e2e tests ([#4644](https://github.com/argoproj/argo-rollouts/issues/4644))
* test e2e against k8s 1.35 ([#4636](https://github.com/argoproj/argo-rollouts/issues/4636))
* Llm disclosure ([#4627](https://github.com/argoproj/argo-rollouts/issues/4627))

### Docs

* Added roadmap (again) ([#4811](https://github.com/argoproj/argo-rollouts/issues/4811))
* minor spelling mistakes ([#4781](https://github.com/argoproj/argo-rollouts/issues/4781))
* explain how to run the UI locally from source ([#4773](https://github.com/argoproj/argo-rollouts/issues/4773))
* explain policy for plugins ([#4738](https://github.com/argoproj/argo-rollouts/issues/4738))
* fix broken Anti Affinity link on canary/bluegreen pages ([#4700](https://github.com/argoproj/argo-rollouts/issues/4700))
* clarify header based routing via plugins ([#4708](https://github.com/argoproj/argo-rollouts/issues/4708))
* add missing argoproj-labs plugins to metric and traffic-router lists ([#4705](https://github.com/argoproj/argo-rollouts/issues/4705))
* Updated workflows readme ([#4640](https://github.com/argoproj/argo-rollouts/issues/4640))
* add rollout secret change best practice ([#4189](https://github.com/argoproj/argo-rollouts/issues/4189))
* update rollout spec for incorrect attribute YAML ([#4633](https://github.com/argoproj/argo-rollouts/issues/4633))
* clarify basic canary options applicability. Fixes [#1821](https://github.com/argoproj/argo-rollouts/issues/1821) ([#4649](https://github.com/argoproj/argo-rollouts/issues/4649))
* Update Changelog ([#4529](https://github.com/argoproj/argo-rollouts/issues/4529))
* Add 'Netease Cloud Music' to USERS.md ([#4594](https://github.com/argoproj/argo-rollouts/issues/4594))
* mention managedFieldsManagers option of Argo CD for GitOps scenarios ([#4586](https://github.com/argoproj/argo-rollouts/issues/4586))
* clarify the v1alpha meaning for Rollouts ([#4587](https://github.com/argoproj/argo-rollouts/issues/4587))
* Add Procore to the list of users ([#4577](https://github.com/argoproj/argo-rollouts/issues/4577))
* **cli:** add mise alternative installation for kubectl plugin ([#4532](https://github.com/argoproj/argo-rollouts/issues/4532))
* **controller:** Resource Plugin Proposal ([#4387](https://github.com/argoproj/argo-rollouts/issues/4387))
* **example:** Update argo-rollouts docs url ([#4599](https://github.com/argoproj/argo-rollouts/issues/4599))

### Feat

* **metricprovider:** make Datadog API request timeout configurable ([#4812](https://github.com/argoproj/argo-rollouts/issues/4812))

### Feat!

* update default Traefik API group to v3 ([#4572](https://github.com/argoproj/argo-rollouts/issues/4572))

### Fix

* allow plugins to implement ping-pong (and not just ALB/Istio) ([#4740](https://github.com/argoproj/argo-rollouts/issues/4740))
* bluegreen analysis prematurely succeeds if new ReplicaSet becomes unsaturated ([#4604](https://github.com/argoproj/argo-rollouts/issues/4604))
* update broken yarn.lock file ([#4603](https://github.com/argoproj/argo-rollouts/issues/4603))
* job with image pull error should not be marked as successful ([#4602](https://github.com/argoproj/argo-rollouts/issues/4602))
* preserve CRD field descriptions for kubectl explain ([#4687](https://github.com/argoproj/argo-rollouts/issues/4687))
* create isolated logger for redactor ([#4703](https://github.com/argoproj/argo-rollouts/issues/4703))
* remove header & mirror routes so rollout can complete. Fixes [#2526](https://github.com/argoproj/argo-rollouts/issues/2526) ([#4307](https://github.com/argoproj/argo-rollouts/issues/4307))
* remove readinessProbe on rollout install ([#4704](https://github.com/argoproj/argo-rollouts/issues/4704))
* allows plugins to implement traffic mirroring (and not just Istio) ([#4643](https://github.com/argoproj/argo-rollouts/issues/4643))
* Typo in VPA deployment description ([#4669](https://github.com/argoproj/argo-rollouts/issues/4669))
* leader lease name from instance id ([#4768](https://github.com/argoproj/argo-rollouts/issues/4768))
* incorrect evaluation of scale down delay on rollback ([#4787](https://github.com/argoproj/argo-rollouts/issues/4787))
* **analysis:** detect infrastructure errors early and mark job analysis as inconclusive ([#4692](https://github.com/argoproj/argo-rollouts/issues/4692))
* **analysis:** improve error messages for AnalysisRun metric evaluation failures. Fixes [#2101](https://github.com/argoproj/argo-rollouts/issues/2101) ([#4680](https://github.com/argoproj/argo-rollouts/issues/4680))
* **controller:** Use maxTrafficWeight instead of hardcoded 100 in checkReplicasAvailable. ([#4646](https://github.com/argoproj/argo-rollouts/issues/4646))
* **controller:** Always reconcile pod metadata ([#4477](https://github.com/argoproj/argo-rollouts/issues/4477))
* **controller:** Exit reconciliation early after in-flight Rollout writes ([#4784](https://github.com/argoproj/argo-rollouts/issues/4784))
* **controller:** Skip analysis runs if no templates are specified ([#4544](https://github.com/argoproj/argo-rollouts/issues/4544))
* **controller:** Cap minPodsPerReplicaSet to rollout spec replicas. Fixes [#4566](https://github.com/argoproj/argo-rollouts/issues/4566) ([#4570](https://github.com/argoproj/argo-rollouts/issues/4570))
* **controller:** ensure progress when canary > desired replicas ([#4619](https://github.com/argoproj/argo-rollouts/issues/4619))
* **controller:** honor stderrthreshold when logtostderr is enabled ([#4673](https://github.com/argoproj/argo-rollouts/issues/4673))
* **controller:** Requeue on stale informer cache instead of writeBackToInformer ([#4786](https://github.com/argoproj/argo-rollouts/issues/4786))
* **controller:** reduce memory by filtering ReplicaSet informer ([#4666](https://github.com/argoproj/argo-rollouts/issues/4666))
* **controller:** convert unstructured→typed to avoid memory bloat ([#4745](https://github.com/argoproj/argo-rollouts/issues/4745))
* **dashboard:** Show page size selector in table view ([#4629](https://github.com/argoproj/argo-rollouts/issues/4629))
* **dashboard:** avoid dialing 0.0.0.0 in newHTTPServer. Fixes [#3931](https://github.com/argoproj/argo-rollouts/issues/3931). ([#4589](https://github.com/argoproj/argo-rollouts/issues/4589))
* **dashboard:** guard null chartValue in metric chart tooltip. Fixes [#4743](https://github.com/argoproj/argo-rollouts/issues/4743) ([#4744](https://github.com/argoproj/argo-rollouts/issues/4744))
* **dashboard:** View full image URI while editing ([#4573](https://github.com/argoproj/argo-rollouts/issues/4573))
* **experiments:** fall back to API when AnalysisRun missing from informer cache. Fixes [#4804](https://github.com/argoproj/argo-rollouts/issues/4804) ([#4805](https://github.com/argoproj/argo-rollouts/issues/4805))
* **metricprovider:** Don't swallow RpcError returned by InitPlugin ([#4762](https://github.com/argoproj/argo-rollouts/issues/4762))
* **metricprovider:** Close HTTP response body ([#4720](https://github.com/argoproj/argo-rollouts/issues/4720))
* **trafficrouting:** cache RPC client to avoid 'Stdout already set' error. Fixes [#3918](https://github.com/argoproj/argo-rollouts/issues/3918) ([#4613](https://github.com/argoproj/argo-rollouts/issues/4613))
* **trafficrouting:** ReplicaSetReferenced does not check istio DestinationRules ([#4560](https://github.com/argoproj/argo-rollouts/issues/4560))
* **trafficrouting:** ensure DestinationRule is updated before SetWeight on rollback ([#4612](https://github.com/argoproj/argo-rollouts/issues/4612))
* **trafficrouting:** parse VirtualService name containing a period correctly ([#4766](https://github.com/argoproj/argo-rollouts/issues/4766))
* **trafficrouting:** set weight before hash for new canary ([#4564](https://github.com/argoproj/argo-rollouts/issues/4564))
* **trafficrouting:** ensure early SetWeight runs after checkReplicasAvailable ([#4639](https://github.com/argoproj/argo-rollouts/issues/4639))

### Refactor

* evaluate conditions after pause context is resolved ([#4785](https://github.com/argoproj/argo-rollouts/issues/4785))
* **deps:** replace pkg/errors with fmt.Errorf ([#4650](https://github.com/argoproj/argo-rollouts/issues/4650))

### Revert

* PR [#4074](https://github.com/argoproj/argo-rollouts/issues/4074) ([#4553](https://github.com/argoproj/argo-rollouts/issues/4553))

### Test

* use t.Log instead of fmt.Println ([#4735](https://github.com/argoproj/argo-rollouts/issues/4735))
* make tests resilient to nil ptr ([#4782](https://github.com/argoproj/argo-rollouts/issues/4782))


<a name="v1.9.3"></a>
## [v1.9.3](https://github.com/argoproj/argo-rollouts/compare/v1.9.2...v1.9.3) (2026-11-03)

### Chore

* bump golang to 1.26.10 (cherry-pick [#5156](https://github.com/argoproj/argo-rollouts/issues/5156) for 1.9) ([#5162](https://github.com/argoproj/argo-rollouts/issues/5162))

### Ci

* Use a composite result for e2e tests (cherry-pick [#4843](https://github.com/argoproj/argo-rollouts/issues/4843) for 1.9) ([#5165](https://github.com/argoproj/argo-rollouts/issues/5165))


<a name="v1.9.2"></a>
## [v1.9.2](https://github.com/argoproj/argo-rollouts/compare/v1.9.1...v1.9.2) (2026-10-12)

### BREAKING CHANGE


the kubectl argo rollouts dashboard command and the bundled
argo-rollouts-dashboard Deployment now bind to 127.0.0.1 by default instead of
0.0.0.0. Deployments that expose the dashboard via a Kubernetes Service must set
--address 0.0.0.0 explicitly.



* docs: write versions in documentation about address argument

Updated warning to important note and clarified dashboard binding behavior for affected versions

---------


<a name="v1.9.1"></a>
## [v1.9.1](https://github.com/argoproj/argo-rollouts/compare/v1.9.0...v1.9.1) (2026-07-06)

### Chore

* Address CVE-2026-35469 (cherry-pick [#4814](https://github.com/argoproj/argo-rollouts/issues/4814) for 1.9) ([#4824](https://github.com/argoproj/argo-rollouts/issues/4824))
* **deps:** update google.golang.org/grpc. Fixes [#4667](https://github.com/argoproj/argo-rollouts/issues/4667) ([#4686](https://github.com/argoproj/argo-rollouts/issues/4686))
* **deps:** update google.golang.org/grpc. Fixes [#4667](https://github.com/argoproj/argo-rollouts/issues/4667) ([#4686](https://github.com/argoproj/argo-rollouts/issues/4686))

### Ci

* pin k3s version to avoid breakage of e2e tests ([#4644](https://github.com/argoproj/argo-rollouts/issues/4644)) ([#4820](https://github.com/argoproj/argo-rollouts/issues/4820))

### Fix

* remove readinessProbe on rollout install ([#4704](https://github.com/argoproj/argo-rollouts/issues/4704))
* create isolated logger for redactor ([#4703](https://github.com/argoproj/argo-rollouts/issues/4703))
* **controller:** honor stderrthreshold when logtostderr is enabled ([#4673](https://github.com/argoproj/argo-rollouts/issues/4673))
* **dashboard:** guard null chartValue in metric chart tooltip. Fixes [#4743](https://github.com/argoproj/argo-rollouts/issues/4743) ([#4744](https://github.com/argoproj/argo-rollouts/issues/4744))
* **deps:** restore go 1.24.9 on release-1.9 after bad grpc cherry-pick
* **trafficrouting:** ensure early SetWeight runs after checkReplicasAvailable ([#4639](https://github.com/argoproj/argo-rollouts/issues/4639))


<a name="v1.9.0"></a>
## [v1.9.0](https://github.com/argoproj/argo-rollouts/compare/v1.9.0-rc3...v1.9.0) (2026-03-19)

### Chore

* **deps:** update debian11 to debian12 ([#4652](https://github.com/argoproj/argo-rollouts/issues/4652))

### Fix

* bluegreen analysis prematurely succeeds if new ReplicaSet becomes unsaturated ([#4604](https://github.com/argoproj/argo-rollouts/issues/4604))
* **controller:** ensure progress when canary > desired replicas ([#4619](https://github.com/argoproj/argo-rollouts/issues/4619))
* **controller:** Use maxTrafficWeight instead of hardcoded 100 in checkReplicasAvailable. ([#4646](https://github.com/argoproj/argo-rollouts/issues/4646))
* **controller:** Always reconcile pod metadata ([#4477](https://github.com/argoproj/argo-rollouts/issues/4477))
* **dashboard:** avoid dialing 0.0.0.0 in newHTTPServer. Fixes [#3931](https://github.com/argoproj/argo-rollouts/issues/3931). ([#4589](https://github.com/argoproj/argo-rollouts/issues/4589))
* **trafficrouting:** ReplicaSetReferenced does not check istio DestinationRules ([#4560](https://github.com/argoproj/argo-rollouts/issues/4560))
* **trafficrouting:** ensure DestinationRule is updated before SetWeight on rollback ([#4612](https://github.com/argoproj/argo-rollouts/issues/4612))
* **trafficrouting:** cache RPC client to avoid 'Stdout already set' error. Fixes [#3918](https://github.com/argoproj/argo-rollouts/issues/3918) ([#4613](https://github.com/argoproj/argo-rollouts/issues/4613))
* **trafficrouting:** ensure early SetWeight runs after checkReplicasAvailable ([#4639](https://github.com/argoproj/argo-rollouts/issues/4639))
* **trafficrouting:** set weight before hash for new canary ([#4564](https://github.com/argoproj/argo-rollouts/issues/4564))


<a name="v1.9.0-rc3"></a>
## [v1.9.0-rc3](https://github.com/argoproj/argo-rollouts/compare/v1.9.0-rc2...v1.9.0-rc3) (2025-11-26)


<a name="v1.9.0-rc2"></a>
## [v1.9.0-rc2](https://github.com/argoproj/argo-rollouts/compare/v1.9.0-rc1...v1.9.0-rc2) (2025-11-18)

### Chore

* switch to *bool for clusterScope ([#4551](https://github.com/argoproj/argo-rollouts/issues/4551))

### Fix

* **controller:** Skip analysis runs if no templates are specified ([#4544](https://github.com/argoproj/argo-rollouts/issues/4544))

### Revert

* PR [#4074](https://github.com/argoproj/argo-rollouts/issues/4074) ([#4553](https://github.com/argoproj/argo-rollouts/issues/4553))


<a name="v1.9.0-rc1"></a>
## [v1.9.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.8.5...v1.9.0-rc1) (2025-11-07)

### Build

* tmate.io is no longer active ([#4417](https://github.com/argoproj/argo-rollouts/issues/4417))

### Chore

* Change enhancement proposal issue wording ([#4414](https://github.com/argoproj/argo-rollouts/issues/4414))
* security fix https://nvd.nist.gov/vuln/detail/CVE-2023-46402 ([#4083](https://github.com/argoproj/argo-rollouts/issues/4083))
* Make sure rollouts abort always has some more detailed message ([#3957](https://github.com/argoproj/argo-rollouts/issues/3957)) ([#4175](https://github.com/argoproj/argo-rollouts/issues/4175))
* bump k8s libraries and go to current supported versions ([#4497](https://github.com/argoproj/argo-rollouts/issues/4497))
* use internal errors util instead of pkg's ([#4171](https://github.com/argoproj/argo-rollouts/issues/4171))
* Add Verkada to the list of users ([#4176](https://github.com/argoproj/argo-rollouts/issues/4176))
* Add Doubble to official USERS.md ([#4214](https://github.com/argoproj/argo-rollouts/issues/4214))
* Fix Traefik name ([#4217](https://github.com/argoproj/argo-rollouts/issues/4217))
* enrich controller startup log with namespace, ports, and insta… ([#4218](https://github.com/argoproj/argo-rollouts/issues/4218))
* Improve logging ([#4266](https://github.com/argoproj/argo-rollouts/issues/4266))
* add canaryStepString route msg ([#4490](https://github.com/argoproj/argo-rollouts/issues/4490))
* fix deprecation (pointer -> ptr) ([#4286](https://github.com/argoproj/argo-rollouts/issues/4286))
* Adding Red Hat to the list ([#4361](https://github.com/argoproj/argo-rollouts/issues/4361))
* make api-proto to support go module style ([#4402](https://github.com/argoproj/argo-rollouts/issues/4402))
* Add UiPath to the list of users ([#4476](https://github.com/argoproj/argo-rollouts/issues/4476))
* **deps:** bump codecov/codecov-action from 5.3.1 to 5.4.0 ([#4157](https://github.com/argoproj/argo-rollouts/issues/4157))
* **deps:** bump softprops/action-gh-release from 2.2.2 to 2.4.1 ([#4489](https://github.com/argoproj/argo-rollouts/issues/4489))
* **deps:** bump amannn/action-semantic-pull-request from 5 to 6 ([#4454](https://github.com/argoproj/argo-rollouts/issues/4454))
* **deps:** bump sigstore/cosign-installer from 3.8.2 to 3.10.0 ([#4448](https://github.com/argoproj/argo-rollouts/issues/4448))
* **deps:** bump docker/login-action from 3.4.0 to 3.6.0 ([#4473](https://github.com/argoproj/argo-rollouts/issues/4473))
* **deps:** bump actions/download-artifact from 4.3.0 to 6.0.0 ([#4512](https://github.com/argoproj/argo-rollouts/issues/4512))
* **deps:** bump github.com/aws/smithy-go from 1.22.4 to 1.23.1 ([#4494](https://github.com/argoproj/argo-rollouts/issues/4494))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.45.1 to 1.45.4 ([#4366](https://github.com/argoproj/argo-rollouts/issues/4366))
* **deps:** bump golang.org/x/sync from 0.11.0 to 0.16.0 ([#4353](https://github.com/argoproj/argo-rollouts/issues/4353))
* **deps:** bump docker/setup-buildx-action from 3.10.0 to 3.11.1 ([#4328](https://github.com/argoproj/argo-rollouts/issues/4328))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.44.1 to 1.45.1 ([#4313](https://github.com/argoproj/argo-rollouts/issues/4313))
* **deps:** bump codecov/codecov-action from 5.4.2 to 5.4.3 ([#4283](https://github.com/argoproj/argo-rollouts/issues/4283))
* **deps:** bump docker/build-push-action from 6.16.0 to 6.18.0 ([#4298](https://github.com/argoproj/argo-rollouts/issues/4298))
* **deps:** bump actions/stale from 9 to 10 ([#4493](https://github.com/argoproj/argo-rollouts/issues/4493))
* **deps:** bump codecov/codecov-action from 5.4.3 to 5.5.1 ([#4492](https://github.com/argoproj/argo-rollouts/issues/4492))
* **deps:** bump softprops/action-gh-release from 2.2.1 to 2.2.2 ([#4243](https://github.com/argoproj/argo-rollouts/issues/4243))
* **deps:** bump actions/download-artifact from 4.2.1 to 4.3.0 ([#4254](https://github.com/argoproj/argo-rollouts/issues/4254))
* **deps:** bump docker/build-push-action from 6.15.0 to 6.16.0 ([#4255](https://github.com/argoproj/argo-rollouts/issues/4255))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.8 to 1.29.14 ([#4230](https://github.com/argoproj/argo-rollouts/issues/4230))
* **deps:** bump codecov/codecov-action from 5.4.0 to 5.4.2 ([#4237](https://github.com/argoproj/argo-rollouts/issues/4237))
* **deps:** bump sigstore/cosign-installer from 3.8.1 to 3.8.2 ([#4247](https://github.com/argoproj/argo-rollouts/issues/4247))
* **deps:** bump github.com/golang-jwt/jwt to 4.5.2 ([#4235](https://github.com/argoproj/argo-rollouts/issues/4235)) ([#4236](https://github.com/argoproj/argo-rollouts/issues/4236))
* **deps:** bump google.golang.org/grpc from 1.70.0 to 1.71.1 ([#4227](https://github.com/argoproj/argo-rollouts/issues/4227))
* **deps:** bump golangci-lang from v1.61.0 to v1.64.8 ([#4213](https://github.com/argoproj/argo-rollouts/issues/4213))
* **deps:** bump google.golang.org/grpc from 1.68.1 to 1.69.0 ([#4001](https://github.com/argoproj/argo-rollouts/issues/4001))
* **deps:** bump golang.org/x/oauth2 from 0.26.0 to 0.29.0 ([#4219](https://github.com/argoproj/argo-rollouts/issues/4219))
* **deps:** bump actions/checkout from 4 to 5 ([#4518](https://github.com/argoproj/argo-rollouts/issues/4518))
* **deps:** bump actions/upload-artifact from 4 to 5 ([#4519](https://github.com/argoproj/argo-rollouts/issues/4519))
* **deps:** bump actions/setup-go from 5.3.0 to 5.4.0 ([#4197](https://github.com/argoproj/argo-rollouts/issues/4197))
* **deps:** bump actions/download-artifact from 4.2.0 to 4.2.1 ([#4198](https://github.com/argoproj/argo-rollouts/issues/4198))
* **deps:** bump docker/login-action from 3.3.0 to 3.4.0 ([#4191](https://github.com/argoproj/argo-rollouts/issues/4191))
* **deps:** bump actions/download-artifact from 4.1.9 to 4.2.0 ([#4194](https://github.com/argoproj/argo-rollouts/issues/4194))
* **deps:** Updated go version in go.mod file ([#4182](https://github.com/argoproj/argo-rollouts/issues/4182))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.44.0 to 1.44.1 ([#4172](https://github.com/argoproj/argo-rollouts/issues/4172))
* **deps:** bump github/codeql-action from 3 to 4 ([#4517](https://github.com/argoproj/argo-rollouts/issues/4517))
* **deps:** bump github.com/stretchr/testify from 1.10.0 to 1.11.1 ([#4516](https://github.com/argoproj/argo-rollouts/issues/4516))
* **deps:** bump slsa-framework/slsa-github-generator from 2.0.0 to 2.1.0 ([#4152](https://github.com/argoproj/argo-rollouts/issues/4152))
* **deps:** bump docker/setup-buildx-action from 3.9.0 to 3.10.0 ([#4167](https://github.com/argoproj/argo-rollouts/issues/4167))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.15 to 1.44.0 ([#4169](https://github.com/argoproj/argo-rollouts/issues/4169))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.53.0 to 2.54.0 ([#4150](https://github.com/argoproj/argo-rollouts/issues/4150))
* **deps:** bump actions/download-artifact from 4.1.8 to 4.1.9 ([#4154](https://github.com/argoproj/argo-rollouts/issues/4154))
* **deps:** bump actions/setup-go from 5.4.0 to 6.0.0 ([#4436](https://github.com/argoproj/argo-rollouts/issues/4436))
* **deps:** bump docker/build-push-action from 6.14.0 to 6.15.0 ([#4158](https://github.com/argoproj/argo-rollouts/issues/4158))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.6 to 1.29.8 ([#4160](https://github.com/argoproj/argo-rollouts/issues/4160))
* **deps:** bump docker/setup-qemu-action from 3.4.0 to 3.6.0 ([#4165](https://github.com/argoproj/argo-rollouts/issues/4165))
* **deps:** bump docker/build-push-action from 6.13.0 to 6.14.0 ([#4141](https://github.com/argoproj/argo-rollouts/issues/4141))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.14 to 1.43.15 ([#4144](https://github.com/argoproj/argo-rollouts/issues/4144))
* **deps:** bump sigstore/cosign-installer from 3.8.0 to 3.8.1 ([#4146](https://github.com/argoproj/argo-rollouts/issues/4146))
* **deps:** bump github.com/spf13/cobra from 1.8.1 to 1.9.1 ([#4135](https://github.com/argoproj/argo-rollouts/issues/4135))
* **deps:** bump github.com/aws/smithy-go from 1.22.2 to 1.22.3 ([#4136](https://github.com/argoproj/argo-rollouts/issues/4136))
* **deps:** bump golang.org/x/sync from 0.10.0 to 0.11.0 ([#4132](https://github.com/argoproj/argo-rollouts/issues/4132))
* **deps:** bump docker/setup-qemu-action from 3.3.0 to 3.4.0 ([#4120](https://github.com/argoproj/argo-rollouts/issues/4120))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.52.0 to 2.53.0 ([#4102](https://github.com/argoproj/argo-rollouts/issues/4102))
* **deps:** bump google.golang.org/protobuf from 1.36.4 to 1.36.5 ([#4119](https://github.com/argoproj/argo-rollouts/issues/4119))
* **deps:** bump docker/setup-buildx-action from 3.8.0 to 3.9.0 ([#4121](https://github.com/argoproj/argo-rollouts/issues/4121))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.12 to 1.43.14 ([#4115](https://github.com/argoproj/argo-rollouts/issues/4115))
* **deps:** bump golang.org/x/oauth2 from 0.25.0 to 0.26.0 ([#4108](https://github.com/argoproj/argo-rollouts/issues/4108))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.4 to 1.29.6 ([#4116](https://github.com/argoproj/argo-rollouts/issues/4116))
* **deps:** bump sigstore/cosign-installer from 3.7.0 to 3.8.0 ([#4105](https://github.com/argoproj/argo-rollouts/issues/4105))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.3 to 1.29.4 ([#4098](https://github.com/argoproj/argo-rollouts/issues/4098))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.11 to 1.43.12 ([#4099](https://github.com/argoproj/argo-rollouts/issues/4099))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.35.0 to 1.36.0 ([#4100](https://github.com/argoproj/argo-rollouts/issues/4100))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.10 to 1.43.11 ([#4091](https://github.com/argoproj/argo-rollouts/issues/4091))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.2 to 1.29.3 ([#4092](https://github.com/argoproj/argo-rollouts/issues/4092))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.9.10 to 5.9.11 ([#4085](https://github.com/argoproj/argo-rollouts/issues/4085))
* **deps:** bump google.golang.org/grpc from 1.69.4 to 1.70.0 ([#4086](https://github.com/argoproj/argo-rollouts/issues/4086))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.9.0 to 5.9.10 ([#4080](https://github.com/argoproj/argo-rollouts/issues/4080))
* **deps:** bump github.com/hashicorp/go-plugin from 1.6.2 to 1.6.3 ([#4081](https://github.com/argoproj/argo-rollouts/issues/4081))
* **deps:** bump google.golang.org/protobuf from 1.36.3 to 1.36.4 ([#4082](https://github.com/argoproj/argo-rollouts/issues/4082))
* **deps:** bump softprops/action-gh-release from 2.1.0 to 2.2.0 ([#3999](https://github.com/argoproj/argo-rollouts/issues/3999))
* **deps:** fix go list -m all show `unknown revision v0.0.0` ([#4071](https://github.com/argoproj/argo-rollouts/issues/4071))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.29.0 to 1.29.2 ([#4077](https://github.com/argoproj/argo-rollouts/issues/4077))
* **deps:** bump docker/build-push-action from 6.12.0 to 6.13.0 ([#4076](https://github.com/argoproj/argo-rollouts/issues/4076))
* **deps:** bump actions/setup-go from 5.2.0 to 5.3.0 ([#4066](https://github.com/argoproj/argo-rollouts/issues/4066))
* **deps:** bump codecov/codecov-action from 5.1.2 to 5.3.1 ([#4075](https://github.com/argoproj/argo-rollouts/issues/4075))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.8 to 1.43.10 ([#4078](https://github.com/argoproj/argo-rollouts/issues/4078))
* **deps:** bump google.golang.org/protobuf from 1.36.2 to 1.36.3 ([#4057](https://github.com/argoproj/argo-rollouts/issues/4057))
* **deps:** bump docker/build-push-action from 6.10.0 to 6.12.0 ([#4050](https://github.com/argoproj/argo-rollouts/issues/4050))
* **deps:** bump docker/setup-qemu-action from 3.2.0 to 3.3.0 ([#4034](https://github.com/argoproj/argo-rollouts/issues/4034))
* **deps:** bump google.golang.org/grpc from 1.69.2 to 1.69.4 ([#4045](https://github.com/argoproj/argo-rollouts/issues/4045))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.6 to 1.43.8 ([#4051](https://github.com/argoproj/argo-rollouts/issues/4051))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.28.10 to 1.29.0 ([#4053](https://github.com/argoproj/argo-rollouts/issues/4053))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.4 to 1.43.6 ([#4039](https://github.com/argoproj/argo-rollouts/issues/4039))
* **deps:** bump sigstore/cosign-installer from 3.10.0 to 4.0.0 ([#4522](https://github.com/argoproj/argo-rollouts/issues/4522))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.28.7 to 1.28.10 ([#4043](https://github.com/argoproj/argo-rollouts/issues/4043))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.32.7 to 1.32.8 ([#4041](https://github.com/argoproj/argo-rollouts/issues/4041))
* **deps:** bump golang.org/x/oauth2 from 0.24.0 to 0.25.0 ([#4027](https://github.com/argoproj/argo-rollouts/issues/4027))
* **deps:** bump softprops/action-gh-release from 2.2.0 to 2.2.1 ([#4028](https://github.com/argoproj/argo-rollouts/issues/4028))
* **deps:** bump google.golang.org/protobuf from 1.36.0 to 1.36.2 ([#4029](https://github.com/argoproj/argo-rollouts/issues/4029))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.28.6 to 1.28.7 ([#4019](https://github.com/argoproj/argo-rollouts/issues/4019))
* **deps:** bump google.golang.org/grpc from 1.69.0 to 1.69.2 ([#4015](https://github.com/argoproj/argo-rollouts/issues/4015))
* **deps:** bump codecov/codecov-action from 5.1.1 to 5.1.2 ([#4014](https://github.com/argoproj/argo-rollouts/issues/4014))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.43.3 to 1.43.4 ([#4020](https://github.com/argoproj/argo-rollouts/issues/4020))
* **deps:** bump google.golang.org/protobuf from 1.35.2 to 1.36.0 ([#4007](https://github.com/argoproj/argo-rollouts/issues/4007))
* **deps:** bump docker/setup-buildx-action from 3.7.1 to 3.8.0 ([#4006](https://github.com/argoproj/argo-rollouts/issues/4006))
* **deps:** bump actions/setup-go from 5.1.0 to 5.2.0 ([#4000](https://github.com/argoproj/argo-rollouts/issues/4000))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.51.3 to 2.52.0 ([#4031](https://github.com/argoproj/argo-rollouts/issues/4031))
* **example:** Remove likely AI generated text ([#4419](https://github.com/argoproj/argo-rollouts/issues/4419))

### Ci

* bump golangci-lint to v2 ([#4290](https://github.com/argoproj/argo-rollouts/issues/4290))

### Docs

* clarify traffic routing, especially for ALB ping-pong ([#4527](https://github.com/argoproj/argo-rollouts/issues/4527))
* new syntax for docs conf ([#4012](https://github.com/argoproj/argo-rollouts/issues/4012))
* fix typos and formatting ([#4498](https://github.com/argoproj/argo-rollouts/issues/4498))
* Fix typos and linguistic errors in documentation / hacktoberfest ([#4483](https://github.com/argoproj/argo-rollouts/issues/4483))
* Add properties usage for Blue/Green and Canary Rollouts with HPA ([#4451](https://github.com/argoproj/argo-rollouts/issues/4451))
*  mention the Kubernetes Downward API in the ephemeral metadata documentation page ([#4025](https://github.com/argoproj/argo-rollouts/issues/4025))
* Correcting typo in best-practices.md ([#4418](https://github.com/argoproj/argo-rollouts/issues/4418))
* add batumbu to USERS.md ([#4389](https://github.com/argoproj/argo-rollouts/issues/4389))
* fix indentation in Rollout YAML ([#4354](https://github.com/argoproj/argo-rollouts/issues/4354))
* proposal for parameterized build system ([#4331](https://github.com/argoproj/argo-rollouts/issues/4331))
* fix traffic manager note ([#4311](https://github.com/argoproj/argo-rollouts/issues/4311))
* Update Changelog ([#4306](https://github.com/argoproj/argo-rollouts/issues/4306))
* fix links in canary docs to other docs ([#4303](https://github.com/argoproj/argo-rollouts/issues/4303))
* explain skew policy between the kubectl plugin and the controller ([#4300](https://github.com/argoproj/argo-rollouts/issues/4300))
* fix broken link ([#4289](https://github.com/argoproj/argo-rollouts/issues/4289))
* adding more information about flag to document ([#4240](https://github.com/argoproj/argo-rollouts/issues/4240)) ([#4280](https://github.com/argoproj/argo-rollouts/issues/4280))
* Update USERS.md - adding Schneider Electric ([#4272](https://github.com/argoproj/argo-rollouts/issues/4272))
* Added Yuno to the USERS.md ([#4262](https://github.com/argoproj/argo-rollouts/issues/4262))
* Fix traffic management link from `features/canary` page ([#4269](https://github.com/argoproj/argo-rollouts/issues/4269))
* mention existing test suite names ([#4267](https://github.com/argoproj/argo-rollouts/issues/4267))
* blue green w/ ALB not supported without downtime ([#4259](https://github.com/argoproj/argo-rollouts/issues/4259))
* Update Changelog ([#4202](https://github.com/argoproj/argo-rollouts/issues/4202))
* Update Changelog ([#4199](https://github.com/argoproj/argo-rollouts/issues/4199))
* Improve the Istio documentation and some grammar tweaks.  Fixes [#4163](https://github.com/argoproj/argo-rollouts/issues/4163) ([#4164](https://github.com/argoproj/argo-rollouts/issues/4164))
* Update USERS.md ([#4162](https://github.com/argoproj/argo-rollouts/issues/4162))
* fix markdown rendering ([#4109](https://github.com/argoproj/argo-rollouts/issues/4109))
* Update Changelog ([#4088](https://github.com/argoproj/argo-rollouts/issues/4088))
* Update Changelog ([#4056](https://github.com/argoproj/argo-rollouts/issues/4056))
* Update Changelog ([#3992](https://github.com/argoproj/argo-rollouts/issues/3992))
* **analysis:** Update analysis docs on valueFrom arg support ([#4509](https://github.com/argoproj/argo-rollouts/issues/4509))
* **analysis:** add docs for consecutiveSuccessLimit ([#3996](https://github.com/argoproj/argo-rollouts/issues/3996))
* **example:** Fix broken links in docs. Fixes [#4382](https://github.com/argoproj/argo-rollouts/issues/4382) ([#4403](https://github.com/argoproj/argo-rollouts/issues/4403))

### Feat

* set start and end time for analysis in Kayenta metric provider ([#4464](https://github.com/argoproj/argo-rollouts/issues/4464))
* exposed scaleDownDelaySeconds field in experiments created via rollouts ([#4388](https://github.com/argoproj/argo-rollouts/issues/4388))
* The `/api` mux server should respect the `--root-path` arg. ([#4430](https://github.com/argoproj/argo-rollouts/issues/4430))
* added available replica pods threshold ([#4341](https://github.com/argoproj/argo-rollouts/issues/4341))
* reconcile pod ephemeral metadata in parallel ([#4130](https://github.com/argoproj/argo-rollouts/issues/4130))
* **dashboard:** Show API failure notification on dashboard. Fixes [#4079](https://github.com/argoproj/argo-rollouts/issues/4079) ([#4468](https://github.com/argoproj/argo-rollouts/issues/4468))
* **dashboard:** add error handling notifications for rollout actions ([#4345](https://github.com/argoproj/argo-rollouts/issues/4345))

### Fix

* update main command description for retry ([#4301](https://github.com/argoproj/argo-rollouts/issues/4301))
* AnalysisRunMetadata should be a pointer to avoid empty bracket creations in k8s ([#4446](https://github.com/argoproj/argo-rollouts/issues/4446))
* don't over reconcile on error ([#4005](https://github.com/argoproj/argo-rollouts/issues/4005))
* remove ReplicaSet write-back ([#4044](https://github.com/argoproj/argo-rollouts/issues/4044))
* correct typo in linter settings key name ([#4094](https://github.com/argoproj/argo-rollouts/issues/4094))
* check ephemeral metadata is set before delete ([#4089](https://github.com/argoproj/argo-rollouts/issues/4089))
* allow full promotion when replica progress threshold is met ([#4480](https://github.com/argoproj/argo-rollouts/issues/4480))
* redo PR 3639 ([#4114](https://github.com/argoproj/argo-rollouts/issues/4114))
* region mapping in Kayenta metric provider ([#4465](https://github.com/argoproj/argo-rollouts/issues/4465))
* proto codegen was not properly working ([#4482](https://github.com/argoproj/argo-rollouts/issues/4482))
* nil pointer on logging ([#4127](https://github.com/argoproj/argo-rollouts/issues/4127))
* add configurable subset level DestinationRules ([#4332](https://github.com/argoproj/argo-rollouts/issues/4332))
* correct typo ([#4375](https://github.com/argoproj/argo-rollouts/issues/4375))
* loop when paused and completed ([#4134](https://github.com/argoproj/argo-rollouts/issues/4134))
* guardrail to not overload stable replicaset ([#3878](https://github.com/argoproj/argo-rollouts/issues/3878))
* Revert "fix(controller):  rollout stuck in `Progressing`. fixes [#3988](https://github.com/argoproj/argo-rollouts/issues/3988)" ([#4201](https://github.com/argoproj/argo-rollouts/issues/4201))
* restarts during updates could cause downtime ([#4221](https://github.com/argoproj/argo-rollouts/issues/4221))
* follow the kustomize directory structure changes for link ([#4224](https://github.com/argoproj/argo-rollouts/issues/4224))
* truncate analysis job name if needed ([#4305](https://github.com/argoproj/argo-rollouts/issues/4305))
* experiment services deletion before reconciling traffic routing in rollouts ([#4310](https://github.com/argoproj/argo-rollouts/issues/4310))
* code weakness of path traversal ([#4278](https://github.com/argoproj/argo-rollouts/issues/4278))
* remove preserveUnknownFields to avoid OutOfSync in ArgoCD. Fixes [#1272](https://github.com/argoproj/argo-rollouts/issues/1272) ([#4277](https://github.com/argoproj/argo-rollouts/issues/4277))
* abort scenario where canary/stable service is not provided ([#4299](https://github.com/argoproj/argo-rollouts/issues/4299))
* Upgrade go-retryablehttp to v0.7.7 ([#3743](https://github.com/argoproj/argo-rollouts/issues/3743))
* **analysis:** prevent promotion on inconclusive background run. Fixes: [#3850](https://github.com/argoproj/argo-rollouts/issues/3850) ([#3873](https://github.com/argoproj/argo-rollouts/issues/3873))
* **cli:** Add generation to RolloutInfo ([#4336](https://github.com/argoproj/argo-rollouts/issues/4336))
* **cli:** update incorrect boolean flag syntax example in cli help output. Fixes [#4112](https://github.com/argoproj/argo-rollouts/issues/4112) ([#4355](https://github.com/argoproj/argo-rollouts/issues/4355))
* **cli:** Include unpause patch in promote full patch. Fixes [#4265](https://github.com/argoproj/argo-rollouts/issues/4265) ([#4412](https://github.com/argoproj/argo-rollouts/issues/4412))
* **cli:** expose AWS API versions in controller CLI. Fixes [#4334](https://github.com/argoproj/argo-rollouts/issues/4334) ([#4368](https://github.com/argoproj/argo-rollouts/issues/4368))
* **controller:** scaling of Deployment after migration to Rollout with workloadRef scaleDown:progressively ([#4322](https://github.com/argoproj/argo-rollouts/issues/4322))
* **controller:**  rollout stuck in `Progressing`. fixes [#3988](https://github.com/argoproj/argo-rollouts/issues/3988) ([#4072](https://github.com/argoproj/argo-rollouts/issues/4072))
* **controller:** don't panic if workload ref is not found ([#4208](https://github.com/argoproj/argo-rollouts/issues/4208))
* **controller:** Fix a bug where failure to update pod Metadata cascades to all other pods ([#4258](https://github.com/argoproj/argo-rollouts/issues/4258))
* **controller:** Fixed broken pprof links [#4037](https://github.com/argoproj/argo-rollouts/issues/4037) ([#4038](https://github.com/argoproj/argo-rollouts/issues/4038))
* **controller:** support simultaneous ALB and NGINX traffic routing validation ([#4460](https://github.com/argoproj/argo-rollouts/issues/4460))
* **controller:** add backward compatibility for --metricsport flag ([#4457](https://github.com/argoproj/argo-rollouts/issues/4457))
* **dashboard:** fix issue where rollout step in ui is blank when setWeight is 0 ([#4521](https://github.com/argoproj/argo-rollouts/issues/4521))
* **dashboard:** Revert react-scripts upgrade due to performance regression. Fixes [#4122](https://github.com/argoproj/argo-rollouts/issues/4122) ([#4166](https://github.com/argoproj/argo-rollouts/issues/4166))
* **dashboard:** fix container image input ([#4274](https://github.com/argoproj/argo-rollouts/issues/4274))
* **deps:** bumping k8s modules to 0.30.14 fixes [#4210](https://github.com/argoproj/argo-rollouts/issues/4210) Rollout CRD and mitigates [#4180](https://github.com/argoproj/argo-rollouts/issues/4180) ([#4212](https://github.com/argoproj/argo-rollouts/issues/4212))
* **experiments:** propagate rolouts labels to experiments and replicasets ([#4118](https://github.com/argoproj/argo-rollouts/issues/4118))
* **experiments:** move recorder event to after experiment reconciliation, fixes [#4021](https://github.com/argoproj/argo-rollouts/issues/4021) ([#4022](https://github.com/argoproj/argo-rollouts/issues/4022))
* **experiments:** fire rollout event on experiment step ([#4124](https://github.com/argoproj/argo-rollouts/issues/4124))
* **metricprovider:** not require address in kubernetes secret for Datadog. Fixes [#4103](https://github.com/argoproj/argo-rollouts/issues/4103) ([#4145](https://github.com/argoproj/argo-rollouts/issues/4145))
* **trafficrouting:** Fix rollback behavior for canary with trafficrouting and .DynamicStableScale=true ([#4035](https://github.com/argoproj/argo-rollouts/issues/4035))
* **trafficrouting:** patch VirtualService when there is only one named route ([#4055](https://github.com/argoproj/argo-rollouts/issues/4055))

### Fix!

* subresource scale selector changed for traffic routed canary ([#4074](https://github.com/argoproj/argo-rollouts/issues/4074))
* make `.spec.selector` immutable ([#4084](https://github.com/argoproj/argo-rollouts/issues/4084))

### Refactor

* **controller:** context refactor ([#4291](https://github.com/argoproj/argo-rollouts/issues/4291))


<a name="v1.8.5"></a>
## [v1.8.5](https://github.com/argoproj/argo-rollouts/compare/v1.8.4...v1.8.5) (2026-10-12)

### Fix

* update yarn.lock with correct dependencies ([#4637](https://github.com/argoproj/argo-rollouts/issues/4637))

### BREAKING CHANGE


the kubectl argo rollouts dashboard command and the bundled
argo-rollouts-dashboard Deployment now bind to 127.0.0.1 by default instead of
0.0.0.0. Deployments that expose the dashboard via a Kubernetes Service must set
--address 0.0.0.0 explicitly.


<a name="v1.8.4"></a>
## [v1.8.4](https://github.com/argoproj/argo-rollouts/compare/v1.8.3...v1.8.4) (2026-01-30)

### Chore

* **deps:** bump github.com/hashicorp/go-plugin from 1.6.2 to 1.6.3 ([#4592](https://github.com/argoproj/argo-rollouts/issues/4592))

### Fix

* bluegreen analysis prematurely succeeds if new ReplicaSet becomes unsaturated ([#4604](https://github.com/argoproj/argo-rollouts/issues/4604))


<a name="v1.8.3"></a>
## [v1.8.3](https://github.com/argoproj/argo-rollouts/compare/v1.8.2...v1.8.3) (2025-05-31)

### Chore

* **deps:** bump github.com/golang-jwt/jwt to 4.5.2 ([#4235](https://github.com/argoproj/argo-rollouts/issues/4235)) ([#4236](https://github.com/argoproj/argo-rollouts/issues/4236))
* **deps:** bump golang.org/x/oauth2 from 0.24.0 to 0.29.0 to fix CVE-2025-22868 ([#4225](https://github.com/argoproj/argo-rollouts/issues/4225))

### Docs

* explain skew policy between the kubectl plugin and the controller ([#4300](https://github.com/argoproj/argo-rollouts/issues/4300))
* blue green w/ ALB not supported without downtime ([#4259](https://github.com/argoproj/argo-rollouts/issues/4259))

### Fix

* abort scenario where canary/stable service is not provided ([#4299](https://github.com/argoproj/argo-rollouts/issues/4299))
* restarts during updates could cause downtime ([#4221](https://github.com/argoproj/argo-rollouts/issues/4221))
* **experiments:** fire rollout event on experiment step ([#4124](https://github.com/argoproj/argo-rollouts/issues/4124))
* **trafficrouting:** patch VirtualService when there is only one named route ([#4055](https://github.com/argoproj/argo-rollouts/issues/4055))


<a name="v1.8.2"></a>
## [v1.8.2](https://github.com/argoproj/argo-rollouts/compare/v1.8.1...v1.8.2) (2025-03-21)

### Fix

* Revert "fix(controller):  rollout stuck in `Progressing`. fixes [#3988](https://github.com/argoproj/argo-rollouts/issues/3988)" ([#4201](https://github.com/argoproj/argo-rollouts/issues/4201))
* **analysis:** prevent promotion on inconclusive background run. Fixes: [#3850](https://github.com/argoproj/argo-rollouts/issues/3850) ([#3873](https://github.com/argoproj/argo-rollouts/issues/3873))


<a name="v1.8.1"></a>
## [v1.8.1](https://github.com/argoproj/argo-rollouts/compare/v1.8.0...v1.8.1) (2025-03-15)

### Chore

* **deps:** Updated go version in go.mod file ([#4182](https://github.com/argoproj/argo-rollouts/issues/4182))

### Docs

* new syntax for docs conf ([#4012](https://github.com/argoproj/argo-rollouts/issues/4012))

### Fix

* guardrail to not overload stable replicaset ([#3878](https://github.com/argoproj/argo-rollouts/issues/3878))
* redo PR 3639 ([#4114](https://github.com/argoproj/argo-rollouts/issues/4114))
* check ephemeral metadata is set before delete ([#4089](https://github.com/argoproj/argo-rollouts/issues/4089))
* correct typo in linter settings key name ([#4094](https://github.com/argoproj/argo-rollouts/issues/4094))
* loop when paused and completed ([#4134](https://github.com/argoproj/argo-rollouts/issues/4134))
* nil pointer on logging ([#4127](https://github.com/argoproj/argo-rollouts/issues/4127))
* Upgrade go-retryablehttp to v0.7.7 ([#3743](https://github.com/argoproj/argo-rollouts/issues/3743))
* **controller:**  rollout stuck in `Progressing`. fixes [#3988](https://github.com/argoproj/argo-rollouts/issues/3988) ([#4072](https://github.com/argoproj/argo-rollouts/issues/4072))
* **dashboard:** Revert react-scripts upgrade due to performance regression. Fixes [#4122](https://github.com/argoproj/argo-rollouts/issues/4122) ([#4166](https://github.com/argoproj/argo-rollouts/issues/4166))
* **metricprovider:** not require address in kubernetes secret for Datadog. Fixes [#4103](https://github.com/argoproj/argo-rollouts/issues/4103) ([#4145](https://github.com/argoproj/argo-rollouts/issues/4145))


<a name="v1.8.0"></a>
## [v1.8.0](https://github.com/argoproj/argo-rollouts/compare/v1.8.0-rc2...v1.8.0) (2024-12-17)


<a name="v1.8.0-rc2"></a>
## [v1.8.0-rc2](https://github.com/argoproj/argo-rollouts/compare/v1.8.0-rc1...v1.8.0-rc2) (2024-12-17)

### Ci

* add testing for k8s 1.30 and 1.31 ([#3858](https://github.com/argoproj/argo-rollouts/issues/3858))

### Docs

* **analysis:** add docs for consecutiveSuccessLimit ([#3996](https://github.com/argoproj/argo-rollouts/issues/3996))

### Fix

* don't over reconcile on error ([#4005](https://github.com/argoproj/argo-rollouts/issues/4005))
* remove ReplicaSet write-back ([#4044](https://github.com/argoproj/argo-rollouts/issues/4044))
* **controller:** Fixed broken pprof links [#4037](https://github.com/argoproj/argo-rollouts/issues/4037) ([#4038](https://github.com/argoproj/argo-rollouts/issues/4038))
* **experiments:** move recorder event to after experiment reconciliation, fixes [#4021](https://github.com/argoproj/argo-rollouts/issues/4021) ([#4022](https://github.com/argoproj/argo-rollouts/issues/4022))


<a name="v1.8.0-rc1"></a>
## [v1.8.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.7.2...v1.8.0-rc1) (2024-12-06)

### Chore

* update the link of DCO in PR template ([#3944](https://github.com/argoproj/argo-rollouts/issues/3944))
* remove some k8s e2e test versions ([#3495](https://github.com/argoproj/argo-rollouts/issues/3495))
* upgrade react-scripts ([#3584](https://github.com/argoproj/argo-rollouts/issues/3584))
* update golangci-lint to v1.61.0 ([#3857](https://github.com/argoproj/argo-rollouts/issues/3857))
* fix and add more cli usage case ([#3592](https://github.com/argoproj/argo-rollouts/issues/3592))
* don't fail code-cov on failure ([#3661](https://github.com/argoproj/argo-rollouts/issues/3661))
* add example for updating all container images in set command ([#3667](https://github.com/argoproj/argo-rollouts/issues/3667))
* add codecov token ([#3623](https://github.com/argoproj/argo-rollouts/issues/3623))
* code coverage for e2e ([#3740](https://github.com/argoproj/argo-rollouts/issues/3740))
* use codecov config and only send merged coverage file ([#3751](https://github.com/argoproj/argo-rollouts/issues/3751))
* Add Cloudflare to users ([#3768](https://github.com/argoproj/argo-rollouts/issues/3768))
* capitalize AS in Dockerfile ([#3781](https://github.com/argoproj/argo-rollouts/issues/3781))
* move ReplicaSet creation and Rollout validation earlier during the reconciliation process. ([#3657](https://github.com/argoproj/argo-rollouts/issues/3657))
* Add Trustly to USERS.md ([#3837](https://github.com/argoproj/argo-rollouts/issues/3837))
* add step plugin proposal ([#3480](https://github.com/argoproj/argo-rollouts/issues/3480))
* **deps:** bump docker/setup-buildx-action from 3.4.0 to 3.5.0 ([#3738](https://github.com/argoproj/argo-rollouts/issues/3738))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.42.2 to 1.42.3 ([#3923](https://github.com/argoproj/argo-rollouts/issues/3923))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.48.2 to 2.50.1 ([#3924](https://github.com/argoproj/argo-rollouts/issues/3924))
* **deps:** bump softprops/action-gh-release from 2.0.8 to 2.0.9 ([#3928](https://github.com/argoproj/argo-rollouts/issues/3928))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.38 to 1.28.1 ([#3917](https://github.com/argoproj/argo-rollouts/issues/3917))
* **deps:** bump github.com/hashicorp/go-plugin from 1.6.1 to 1.6.2 ([#3908](https://github.com/argoproj/argo-rollouts/issues/3908))
* **deps:** bump actions/setup-go from 5.0.2 to 5.1.0 ([#3912](https://github.com/argoproj/argo-rollouts/issues/3912))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.32.2 to 1.32.3 ([#3919](https://github.com/argoproj/argo-rollouts/issues/3919))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.50.1 to 2.51.3 ([#3939](https://github.com/argoproj/argo-rollouts/issues/3939))
* **deps:** bump google.golang.org/grpc from 1.66.2 to 1.67.1 ([#3903](https://github.com/argoproj/argo-rollouts/issues/3903))
* **deps:** bump docker/setup-buildx-action from 3.6.1 to 3.7.1 ([#3876](https://github.com/argoproj/argo-rollouts/issues/3876))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.40.8 to 1.42.2 ([#3901](https://github.com/argoproj/argo-rollouts/issues/3901))
* **deps:** bump github.com/aws/smithy-go from 1.21.0 to 1.22.0 ([#3885](https://github.com/argoproj/argo-rollouts/issues/3885))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.31.0 to 1.32.2 ([#3886](https://github.com/argoproj/argo-rollouts/issues/3886))
* **deps:** bump google.golang.org/protobuf from 1.34.2 to 1.35.1 ([#3887](https://github.com/argoproj/argo-rollouts/issues/3887))
* **deps:** bump golang.org/x/oauth2 from 0.22.0 to 0.23.0 ([#3841](https://github.com/argoproj/argo-rollouts/issues/3841))
* **deps:** bump codecov/codecov-action from 4.5.0 to 4.6.0 ([#3865](https://github.com/argoproj/argo-rollouts/issues/3865))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.45.0 to 2.48.2 ([#3874](https://github.com/argoproj/argo-rollouts/issues/3874))
* **deps:** bump sigstore/cosign-installer from 3.6.0 to 3.7.0 ([#3875](https://github.com/argoproj/argo-rollouts/issues/3875))
* **deps:** bump docker/build-push-action from 6.8.0 to 6.9.0 ([#3863](https://github.com/argoproj/argo-rollouts/issues/3863))
* **deps:** bump docker/build-push-action from 6.7.0 to 6.8.0 ([#3860](https://github.com/argoproj/argo-rollouts/issues/3860))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.33 to 1.27.38 ([#3851](https://github.com/argoproj/argo-rollouts/issues/3851))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.40.5 to 1.40.8 ([#3838](https://github.com/argoproj/argo-rollouts/issues/3838))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.43.1 to 2.45.0 ([#3829](https://github.com/argoproj/argo-rollouts/issues/3829))
* **deps:** bump google.golang.org/grpc from 1.65.0 to 1.66.2 ([#3831](https://github.com/argoproj/argo-rollouts/issues/3831))
* **deps:** bump softprops/action-gh-release from 2.0.9 to 2.1.0 ([#3938](https://github.com/argoproj/argo-rollouts/issues/3938))
* **deps:** bump peter-evans/create-pull-request from 6 to 7 ([#3819](https://github.com/argoproj/argo-rollouts/issues/3819))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.31 to 1.27.33 ([#3822](https://github.com/argoproj/argo-rollouts/issues/3822))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.30 to 1.27.31 ([#3807](https://github.com/argoproj/argo-rollouts/issues/3807))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.40.3 to 1.40.5 ([#3808](https://github.com/argoproj/argo-rollouts/issues/3808))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.27 to 1.27.30 ([#3804](https://github.com/argoproj/argo-rollouts/issues/3804))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.42.3 to 1.42.4 ([#3935](https://github.com/argoproj/argo-rollouts/issues/3935))
* **deps:** bump github.com/newrelic/newrelic-client-go/v2 from 2.41.2 to 2.43.1 ([#3793](https://github.com/argoproj/argo-rollouts/issues/3793))
* **deps:** bump github.com/aws/smithy-go from 1.20.3 to 1.20.4 ([#3794](https://github.com/argoproj/argo-rollouts/issues/3794))
* **deps:** bump docker/build-push-action from 6.6.1 to 6.7.0 ([#3791](https://github.com/argoproj/argo-rollouts/issues/3791))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 from 2.13.0 to 2.14.0 ([#3786](https://github.com/argoproj/argo-rollouts/issues/3786))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.32.3 to 1.32.4 ([#3934](https://github.com/argoproj/argo-rollouts/issues/3934))
* **deps:** bump docker/build-push-action from 6.5.0 to 6.6.1 ([#3776](https://github.com/argoproj/argo-rollouts/issues/3776))
* **deps:** bump sigstore/cosign-installer from 3.5.0 to 3.6.0 ([#3777](https://github.com/argoproj/argo-rollouts/issues/3777))
* **deps:** bump golang.org/x/oauth2 from 0.21.0 to 0.22.0 ([#3766](https://github.com/argoproj/argo-rollouts/issues/3766))
* **deps:** bump docker/build-push-action from 6.9.0 to 6.10.0 ([#3963](https://github.com/argoproj/argo-rollouts/issues/3963))
* **deps:** bump docker/setup-buildx-action from 3.5.0 to 3.6.1 ([#3755](https://github.com/argoproj/argo-rollouts/issues/3755))
* **deps:** bump google.golang.org/protobuf from 1.35.1 to 1.35.2 ([#3950](https://github.com/argoproj/argo-rollouts/issues/3950))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.26 to 1.27.27 ([#3732](https://github.com/argoproj/argo-rollouts/issues/3732))
* **deps:** bump softprops/action-gh-release from 2.0.6 to 2.0.8 ([#3733](https://github.com/argoproj/argo-rollouts/issues/3733))
* **deps:** bump golang.org/x/oauth2 from 0.23.0 to 0.24.0 ([#3949](https://github.com/argoproj/argo-rollouts/issues/3949))
* **deps:** bump docker/setup-qemu-action from 3.1.0 to 3.2.0 ([#3736](https://github.com/argoproj/argo-rollouts/issues/3736))
* **deps:** bump docker/build-push-action from 6.4.0 to 6.5.0 ([#3737](https://github.com/argoproj/argo-rollouts/issues/3737))
* **deps:** bump codecov/codecov-action from 4.6.0 to 5.0.7 ([#3961](https://github.com/argoproj/argo-rollouts/issues/3961))
* **deps:** bump docker/login-action from 3.2.0 to 3.3.0 ([#3739](https://github.com/argoproj/argo-rollouts/issues/3739))
* **deps:** bump docker/build-push-action from 6.3.0 to 6.4.0 ([#3723](https://github.com/argoproj/argo-rollouts/issues/3723))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.24 to 1.27.26 ([#3717](https://github.com/argoproj/argo-rollouts/issues/3717))
* **deps:** bump actions/setup-go from 5.0.1 to 5.0.2 ([#3716](https://github.com/argoproj/argo-rollouts/issues/3716))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.40.1 to 1.40.3 ([#3719](https://github.com/argoproj/argo-rollouts/issues/3719))
* **deps:** bump docker/setup-qemu-action from 3.0.0 to 3.1.0 ([#3696](https://github.com/argoproj/argo-rollouts/issues/3696))
* **deps:** bump docker/build-push-action from 6.2.0 to 6.3.0 ([#3697](https://github.com/argoproj/argo-rollouts/issues/3697))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.23 to 1.27.24 ([#3698](https://github.com/argoproj/argo-rollouts/issues/3698))
* **deps:** bump docker/setup-buildx-action from 3.3.0 to 3.4.0 ([#3705](https://github.com/argoproj/argo-rollouts/issues/3705))
* **deps:** bump google.golang.org/grpc from 1.64.0 to 1.65.0 ([#3694](https://github.com/argoproj/argo-rollouts/issues/3694))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.22 to 1.27.23 ([#3695](https://github.com/argoproj/argo-rollouts/issues/3695))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.28.1 to 1.28.6 ([#3981](https://github.com/argoproj/argo-rollouts/issues/3981))
* **deps:** bump github.com/aws/smithy-go from 1.20.2 to 1.20.3 ([#3685](https://github.com/argoproj/argo-rollouts/issues/3685))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.38.7 to 1.40.1 ([#3687](https://github.com/argoproj/argo-rollouts/issues/3687))
* **deps:** bump softprops/action-gh-release from 2.0.5 to 2.0.6 ([#3656](https://github.com/argoproj/argo-rollouts/issues/3656))
* **deps:** bump docker/build-push-action from 6.1.0 to 6.2.0 ([#3676](https://github.com/argoproj/argo-rollouts/issues/3676))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.19 to 1.27.22 ([#3680](https://github.com/argoproj/argo-rollouts/issues/3680))
* **deps:** bump docker/build-push-action from 6.0.2 to 6.1.0 ([#3662](https://github.com/argoproj/argo-rollouts/issues/3662))
* **deps:** bump docker/build-push-action from 6.0.0 to 6.0.2 ([#3659](https://github.com/argoproj/argo-rollouts/issues/3659))
* **deps:** bump google.golang.org/grpc from 1.67.1 to 1.68.1 ([#3979](https://github.com/argoproj/argo-rollouts/issues/3979))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.18 to 1.27.19 ([#3646](https://github.com/argoproj/argo-rollouts/issues/3646))
* **deps:** bump docker/build-push-action from 5.4.0 to 6.0.0 ([#3644](https://github.com/argoproj/argo-rollouts/issues/3644))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.38.6 to 1.38.7 ([#3647](https://github.com/argoproj/argo-rollouts/issues/3647))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.42.4 to 1.43.3 ([#3980](https://github.com/argoproj/argo-rollouts/issues/3980))
* **deps:** bump github.com/spf13/cobra from 1.8.0 to 1.8.1 ([#3640](https://github.com/argoproj/argo-rollouts/issues/3640))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.38.0 to 1.38.6 ([#3619](https://github.com/argoproj/argo-rollouts/issues/3619))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.16 to 1.27.18 ([#3625](https://github.com/argoproj/argo-rollouts/issues/3625))
* **deps:** bump google.golang.org/protobuf from 1.34.1 to 1.34.2 ([#3633](https://github.com/argoproj/argo-rollouts/issues/3633))
* **deps:** bump codecov/codecov-action from 4.4.1 to 4.5.0 ([#3634](https://github.com/argoproj/argo-rollouts/issues/3634))
* **deps:** bump docker/build-push-action from 5.3.0 to 5.4.0 ([#3624](https://github.com/argoproj/argo-rollouts/issues/3624))
* **deps:** bump golang.org/x/oauth2 from 0.20.0 to 0.21.0 ([#3631](https://github.com/argoproj/argo-rollouts/issues/3631))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.31.1 to 1.31.3 ([#3620](https://github.com/argoproj/argo-rollouts/issues/3620))
* **deps:** bump actions/setup-go from 5.0.0 to 5.0.1 ([#3552](https://github.com/argoproj/argo-rollouts/issues/3552))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.27.0 to 1.27.2 ([#3621](https://github.com/argoproj/argo-rollouts/issues/3621))
* **deps:** bump docker/login-action from 3.1.0 to 3.2.0 ([#3604](https://github.com/argoproj/argo-rollouts/issues/3604))
* **deps:** bump github.com/hashicorp/go-plugin from 1.6.0 to 1.6.1 ([#3606](https://github.com/argoproj/argo-rollouts/issues/3606))
* **deps:** bump google.golang.org/grpc from 1.63.2 to 1.64.0 ([#3607](https://github.com/argoproj/argo-rollouts/issues/3607))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.30.5 to 1.31.1 ([#3608](https://github.com/argoproj/argo-rollouts/issues/3608))
* **deps:** bump golang.org/x/oauth2 from 0.19.0 to 0.20.0 ([#3554](https://github.com/argoproj/argo-rollouts/issues/3554))
* **deps:** bump golangci/golangci-lint-action from 5 to 6 ([#3556](https://github.com/argoproj/argo-rollouts/issues/3556))
* **deps:** bump google.golang.org/protobuf from 1.34.0 to 1.34.1 ([#3557](https://github.com/argoproj/argo-rollouts/issues/3557))
* **deps:** bump softprops/action-gh-release from 2.0.4 to 2.0.5 ([#3561](https://github.com/argoproj/argo-rollouts/issues/3561))
* **deps:** bump codecov/codecov-action from 4.3.1 to 4.4.1 ([#3588](https://github.com/argoproj/argo-rollouts/issues/3588))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.11 to 1.27.16 ([#3597](https://github.com/argoproj/argo-rollouts/issues/3597))
* **deps:** update golang to 1.23 ([#3987](https://github.com/argoproj/argo-rollouts/issues/3987))
* **deps:** bump google.golang.org/protobuf from 1.33.0 to 1.34.0 ([#3548](https://github.com/argoproj/argo-rollouts/issues/3548))
* **deps:** bump codecov/codecov-action from 4.3.0 to 4.3.1 ([#3550](https://github.com/argoproj/argo-rollouts/issues/3550))
* **deps:** bump codecov/codecov-action from 5.0.7 to 5.1.1 ([#3986](https://github.com/argoproj/argo-rollouts/issues/3986))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.37.0 to 1.38.0 ([#3525](https://github.com/argoproj/argo-rollouts/issues/3525))
* **deps:** bump golangci/golangci-lint-action from 4 to 5 ([#3540](https://github.com/argoproj/argo-rollouts/issues/3540))
* **deps:** bump sigstore/cosign-installer from 3.4.0 to 3.5.0 ([#3522](https://github.com/argoproj/argo-rollouts/issues/3522))
* **deps:** bump slsa-framework/slsa-github-generator from 1.10.0 to 2.0.0 ([#3537](https://github.com/argoproj/argo-rollouts/issues/3537))
* **deps:** bump codecov/codecov-action from 4.2.0 to 4.3.0 ([#3517](https://github.com/argoproj/argo-rollouts/issues/3517))
* **deps:** bump go version to 1.22 ([#3516](https://github.com/argoproj/argo-rollouts/issues/3516))
* **deps:** bump google.golang.org/grpc from 1.63.0 to 1.63.2 ([#3512](https://github.com/argoproj/argo-rollouts/issues/3512))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.10 to 1.27.11 ([#3510](https://github.com/argoproj/argo-rollouts/issues/3510))
* **deps:** bump peaceiris/actions-gh-pages from 3 to 4 ([#3513](https://github.com/argoproj/argo-rollouts/issues/3513))
* **deps:** bump docker/setup-buildx-action from 3.2.0 to 3.3.0 ([#3514](https://github.com/argoproj/argo-rollouts/issues/3514))
* **deps:** bump google.golang.org/grpc from 1.62.1 to 1.63.0 ([#3497](https://github.com/argoproj/argo-rollouts/issues/3497))
* **deps:** bump github.com/prometheus/client_model from 0.6.0 to 0.6.1 ([#3499](https://github.com/argoproj/argo-rollouts/issues/3499))
* **deps:** bump golang.org/x/oauth2 from 0.18.0 to 0.19.0 ([#3506](https://github.com/argoproj/argo-rollouts/issues/3506))
* **deps:** bump codecov/codecov-action from 4.1.1 to 4.2.0 ([#3500](https://github.com/argoproj/argo-rollouts/issues/3500))
* **deps:** bump github.com/stretchr/testify from 1.9.0 to 1.10.0 ([#3985](https://github.com/argoproj/argo-rollouts/issues/3985))

### Docs

* fix broken links ([#3962](https://github.com/argoproj/argo-rollouts/issues/3962))
* add descriptions for additional default trigger templates ([#3960](https://github.com/argoproj/argo-rollouts/issues/3960))
* document dynamicStableScale ([#3978](https://github.com/argoproj/argo-rollouts/issues/3978))
* add 7shifts to users.md ([#3965](https://github.com/argoproj/argo-rollouts/issues/3965))
* add CarGurus to users.md ([#3940](https://github.com/argoproj/argo-rollouts/issues/3940))
* Add technique for ConfigMap change detection in Rollout ([#3515](https://github.com/argoproj/argo-rollouts/issues/3515))
* document canary step plugin (alpha) ([#3906](https://github.com/argoproj/argo-rollouts/issues/3906))
* GTW API support changed to Gloo Gateway instead of GloodMesh ([#3914](https://github.com/argoproj/argo-rollouts/issues/3914))
* Add Amadeus to Users.md ([#3527](https://github.com/argoproj/argo-rollouts/issues/3527))
* add TBC Bank to USERS.md ([#3871](https://github.com/argoproj/argo-rollouts/issues/3871))
* Update specification document ([#3877](https://github.com/argoproj/argo-rollouts/issues/3877))
* clarify supported deployment strategies ([#3823](https://github.com/argoproj/argo-rollouts/issues/3823))
* Update metric job docs with some of the available config options ([#3839](https://github.com/argoproj/argo-rollouts/issues/3839))
* Clarify analysis count with value 0 ([#3847](https://github.com/argoproj/argo-rollouts/issues/3847))
* fix a link to e2e.yaml ([#3834](https://github.com/argoproj/argo-rollouts/issues/3834))
* Update Changelog ([#3788](https://github.com/argoproj/argo-rollouts/issues/3788))
* remove obsolete roadmap page ([#3783](https://github.com/argoproj/argo-rollouts/issues/3783))
* Update ephemeral-metadata.md with a small fix ([#3782](https://github.com/argoproj/argo-rollouts/issues/3782))
* add Priceline to USERS.md ([#3764](https://github.com/argoproj/argo-rollouts/issues/3764))
* added clarifications for short releases ([#3753](https://github.com/argoproj/argo-rollouts/issues/3753))
* correct the case that autoPromotionSeconds feature is ignored ([#2388](https://github.com/argoproj/argo-rollouts/issues/2388))
* copy omission in rollout docs ([#3690](https://github.com/argoproj/argo-rollouts/issues/3690))
* Update Changelog ([#3666](https://github.com/argoproj/argo-rollouts/issues/3666))
* Update Changelog ([#3632](https://github.com/argoproj/argo-rollouts/issues/3632))
* provide recommendation for strategies ([#3531](https://github.com/argoproj/argo-rollouts/issues/3531))
* Update Changelog ([#3507](https://github.com/argoproj/argo-rollouts/issues/3507))
* **analysis:** new plugin is added to the documentation ([#3915](https://github.com/argoproj/argo-rollouts/issues/3915))
* **analysis:** plugin url is changed and redirected to argoproj-labs project ([#3922](https://github.com/argoproj/argo-rollouts/issues/3922))

### Feat

* New Prometheus metric: build_info ([#3591](https://github.com/argoproj/argo-rollouts/issues/3591))
* support multi account Datadog metrics provider ([#3787](https://github.com/argoproj/argo-rollouts/issues/3787))
* **analysis:** Add ConsecutiveSuccessLimit feature to Analysis ([#3970](https://github.com/argoproj/argo-rollouts/issues/3970))
* **analysis:** Returns the resolved query as metadata in the New Relic provider ([#3715](https://github.com/argoproj/argo-rollouts/issues/3715))
* **analysis:** Adds timeout property to NewRelic metrics provider. Resolves: [#3741](https://github.com/argoproj/argo-rollouts/issues/3741) ([#3742](https://github.com/argoproj/argo-rollouts/issues/3742))
* **controller:** enable pprof profiling support ([#3769](https://github.com/argoproj/argo-rollouts/issues/3769))
* **controller:** add canary steps plugin ([#3521](https://github.com/argoproj/argo-rollouts/issues/3521))
* **controller:** Allow specifying full annotations for nginx canary ingresses. ([#3671](https://github.com/argoproj/argo-rollouts/issues/3671))
* **dashboard:** change the color of the current rollout step ([#3526](https://github.com/argoproj/argo-rollouts/issues/3526))
* **metricprovider:** credentials to download plugin ([#3905](https://github.com/argoproj/argo-rollouts/issues/3905))
* **metricprovider:** add prometheus range query support ([#3704](https://github.com/argoproj/argo-rollouts/issues/3704))

### Fix

* add update verb to ClusterRole permissions for scaleDown feature. Fixes [#3672](https://github.com/argoproj/argo-rollouts/issues/3672) ([#3675](https://github.com/argoproj/argo-rollouts/issues/3675))
* e2e test results processing change key name to run-id ([#3744](https://github.com/argoproj/argo-rollouts/issues/3744))
* Update loader-utils to 2.0.4 ([#3601](https://github.com/argoproj/argo-rollouts/issues/3601))
* remove condition where header routes can stay directed at empty service in preemption ([#3898](https://github.com/argoproj/argo-rollouts/issues/3898))
* add secrets so we can download across workflows ([#3746](https://github.com/argoproj/argo-rollouts/issues/3746))
* rollout should skip timeout when paused ([#3711](https://github.com/argoproj/argo-rollouts/issues/3711))
* check isScalingEvent only on stable and newRS ([#3883](https://github.com/argoproj/argo-rollouts/issues/3883))
* rs conflict with fallback to patch ([#3559](https://github.com/argoproj/argo-rollouts/issues/3559))
* verify the weight of the alb at the end of the rollout ([#3627](https://github.com/argoproj/argo-rollouts/issues/3627))
* stop rollout from entering degraded state during blueGreen pause. Fixes [#3843](https://github.com/argoproj/argo-rollouts/issues/3843) ([#3845](https://github.com/argoproj/argo-rollouts/issues/3845))
* when Rollout has pingpong and stable/canary service defined, only alb traffic management uses pingpong. ([#3628](https://github.com/argoproj/argo-rollouts/issues/3628))
* protocol missing in ambassador canary mapping creation. Fixes  [#3593](https://github.com/argoproj/argo-rollouts/issues/3593) ([#3603](https://github.com/argoproj/argo-rollouts/issues/3603))
* Change indentation to properly render Markdown - fixes [#3509](https://github.com/argoproj/argo-rollouts/issues/3509) ([#3511](https://github.com/argoproj/argo-rollouts/issues/3511))
* Add volume for plugin and tmp folder ([#3546](https://github.com/argoproj/argo-rollouts/issues/3546))
* replicaSet not scaled down due to incorrect annotations ([#3762](https://github.com/argoproj/argo-rollouts/issues/3762)) ([#3784](https://github.com/argoproj/argo-rollouts/issues/3784))
* don't default datadog aggregator ([#3643](https://github.com/argoproj/argo-rollouts/issues/3643))
* Support kustomize v5 labels transformer. Fixes [#3105](https://github.com/argoproj/argo-rollouts/issues/3105) ([#3775](https://github.com/argoproj/argo-rollouts/issues/3775))
* separate  e2e and unit test reporting uploads ([#3747](https://github.com/argoproj/argo-rollouts/issues/3747))
* retain non-nginx canary annotations. Fixes: [#1070](https://github.com/argoproj/argo-rollouts/issues/1070) ([#3806](https://github.com/argoproj/argo-rollouts/issues/3806))
* docs site version selector broken ([#3590](https://github.com/argoproj/argo-rollouts/issues/3590))
* **analysis:** explicitly set datadog aggregator to last only on v2 ([#3730](https://github.com/argoproj/argo-rollouts/issues/3730))
* **analysis:** Take RollbackWindow into account when Reconciling Analysis Runs. Fixes [#3669](https://github.com/argoproj/argo-rollouts/issues/3669) ([#3670](https://github.com/argoproj/argo-rollouts/issues/3670))
* **controller:** use the stableRS from the rollout context rather tha… ([#3664](https://github.com/argoproj/argo-rollouts/issues/3664))
* **controller:** weighted experiment validation should allow delegating to trafficRouter plugins ([#3909](https://github.com/argoproj/argo-rollouts/issues/3909))
* **controller:** Corrects the logic of comparing sha256 has. Fixes [#3519](https://github.com/argoproj/argo-rollouts/issues/3519) ([#3520](https://github.com/argoproj/argo-rollouts/issues/3520))
* **controller:** Get the right resourceName for traefik.io.Fixes [#3615](https://github.com/argoproj/argo-rollouts/issues/3615) ([#3759](https://github.com/argoproj/argo-rollouts/issues/3759))
* **controller:** fix race condition in updating ephemeral metadata ([#3975](https://github.com/argoproj/argo-rollouts/issues/3975))
* **dashboard:** Update pod status logic to support native sidecars. Fixes [#3366](https://github.com/argoproj/argo-rollouts/issues/3366) ([#3639](https://github.com/argoproj/argo-rollouts/issues/3639))
* **dashboard:** No redirect loop when running on root. Fixes [#3967](https://github.com/argoproj/argo-rollouts/issues/3967) ([#3968](https://github.com/argoproj/argo-rollouts/issues/3968))
* **dashboard:** parse analysis values with JSON5 to handle NaN. Fixes [#2758](https://github.com/argoproj/argo-rollouts/issues/2758) ([#3801](https://github.com/argoproj/argo-rollouts/issues/3801))
* **dashboard:** analysis modal crashed when value not valid ([#3881](https://github.com/argoproj/argo-rollouts/issues/3881))
* **dashboard:** Cleanup viewcontroller after each request. Fixes [#2095](https://github.com/argoproj/argo-rollouts/issues/2095) ([#3966](https://github.com/argoproj/argo-rollouts/issues/3966))
* **metricprovider:** fix handling null values in datadog ([#3893](https://github.com/argoproj/argo-rollouts/issues/3893))
* **metricprovider:** reuse http.Transport for http.Client ([#3780](https://github.com/argoproj/argo-rollouts/issues/3780))
* **trafficrouting:** add nil check for desired annotations map in ALB… ([#3853](https://github.com/argoproj/argo-rollouts/issues/3853))
* **trafficrouting:** Fix downtime on initial deployment using Istio DestinationRule Subsets. Fixes [#2507](https://github.com/argoproj/argo-rollouts/issues/2507) ([#3602](https://github.com/argoproj/argo-rollouts/issues/3602))


<a name="v1.7.2"></a>
## [v1.7.2](https://github.com/argoproj/argo-rollouts/compare/v1.7.1...v1.7.2) (2024-08-12)

### Fix

* replicaSet not scaled down due to incorrect annotations ([#3762](https://github.com/argoproj/argo-rollouts/issues/3762)) ([#3784](https://github.com/argoproj/argo-rollouts/issues/3784))
* add update verb to ClusterRole permissions for scaleDown feature. Fixes [#3672](https://github.com/argoproj/argo-rollouts/issues/3672) ([#3675](https://github.com/argoproj/argo-rollouts/issues/3675))
* **analysis:** explicitly set datadog aggregator to last only on v2 ([#3730](https://github.com/argoproj/argo-rollouts/issues/3730))
* **analysis:** Take RollbackWindow into account when Reconciling Analysis Runs. Fixes [#3669](https://github.com/argoproj/argo-rollouts/issues/3669) ([#3670](https://github.com/argoproj/argo-rollouts/issues/3670))
* **controller:** Get the right resourceName for traefik.io.Fixes [#3615](https://github.com/argoproj/argo-rollouts/issues/3615) ([#3759](https://github.com/argoproj/argo-rollouts/issues/3759))
* **controller:** use the stableRS from the rollout context rather tha… ([#3664](https://github.com/argoproj/argo-rollouts/issues/3664))
* **dashboard:** Update pod status logic to support native sidecars. Fixes [#3366](https://github.com/argoproj/argo-rollouts/issues/3366) ([#3639](https://github.com/argoproj/argo-rollouts/issues/3639))
* **metricprovider:** reuse http.Transport for http.Client ([#3780](https://github.com/argoproj/argo-rollouts/issues/3780))


<a name="v1.7.1"></a>
## [v1.7.1](https://github.com/argoproj/argo-rollouts/compare/v1.7.0...v1.7.1) (2024-06-22)

### Fix

* docs site version selector broken ([#3590](https://github.com/argoproj/argo-rollouts/issues/3590))
* don't default datadog aggregator ([#3643](https://github.com/argoproj/argo-rollouts/issues/3643))
* Add volume for plugin and tmp folder ([#3546](https://github.com/argoproj/argo-rollouts/issues/3546))


<a name="v1.7.0"></a>
## [v1.7.0](https://github.com/argoproj/argo-rollouts/compare/v1.7.0-rc1...v1.7.0) (2024-06-12)

### Fix

* verify the weight of the alb at the end of the rollout ([#3627](https://github.com/argoproj/argo-rollouts/issues/3627))
* when Rollout has pingpong and stable/canary service defined, only alb traffic management uses pingpong. ([#3628](https://github.com/argoproj/argo-rollouts/issues/3628))
* protocol missing in ambassador canary mapping creation. Fixes  [#3593](https://github.com/argoproj/argo-rollouts/issues/3593) ([#3603](https://github.com/argoproj/argo-rollouts/issues/3603))
* rs conflict with fallback to patch ([#3559](https://github.com/argoproj/argo-rollouts/issues/3559))
* **controller:** Corrects the logic of comparing sha256 has. Fixes [#3519](https://github.com/argoproj/argo-rollouts/issues/3519) ([#3520](https://github.com/argoproj/argo-rollouts/issues/3520))


<a name="v1.7.0-rc1"></a>
## [v1.7.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.6.6...v1.7.0-rc1) (2024-04-03)

### Build

* **deps:** always resolve momentjs version 2.29.4 ([#3182](https://github.com/argoproj/argo-rollouts/issues/3182))

### Chore

* fix PodSecurity warning ([#3424](https://github.com/argoproj/argo-rollouts/issues/3424))
* add WeLab Bank to users.md ([#2996](https://github.com/argoproj/argo-rollouts/issues/2996))
* change file name for readthedocs compatibility ([#2999](https://github.com/argoproj/argo-rollouts/issues/2999))
* Update users doc with CircleCI ([#3028](https://github.com/argoproj/argo-rollouts/issues/3028))
* bump k8s versions to 1.29 ([#3494](https://github.com/argoproj/argo-rollouts/issues/3494))
* updating getCanaryConfigId to be more efficient with better error handling ([#3070](https://github.com/argoproj/argo-rollouts/issues/3070))
* add missing rollout fields ([#3062](https://github.com/argoproj/argo-rollouts/issues/3062))
* upgrade cosign ([#3139](https://github.com/argoproj/argo-rollouts/issues/3139))
* add OpenSSF Scorecard badge ([#3154](https://github.com/argoproj/argo-rollouts/issues/3154))
* add test for reconcileEphemeralMetadata() ([#3163](https://github.com/argoproj/argo-rollouts/issues/3163))
* leave the validation of setHeaderRoute to the plugin when plugins is not empty. ([#2898](https://github.com/argoproj/argo-rollouts/issues/2898))
* fix lint errors reported by golangci-lint ([#3458](https://github.com/argoproj/argo-rollouts/issues/3458))
* fix unit test data races ([#3478](https://github.com/argoproj/argo-rollouts/issues/3478)) ([#3479](https://github.com/argoproj/argo-rollouts/issues/3479))
* added organization to users.md ([#3481](https://github.com/argoproj/argo-rollouts/issues/3481))
* set webpack hashFunction to modern sha256, remove legacy-provider. Fixes [#2609](https://github.com/argoproj/argo-rollouts/issues/2609) ([#3475](https://github.com/argoproj/argo-rollouts/issues/3475))
* remove year from codegen license  ([#3282](https://github.com/argoproj/argo-rollouts/issues/3282))
* update follow-redirects to 1.15.5 ([#3314](https://github.com/argoproj/argo-rollouts/issues/3314))
* add logging context around replicaset updates ([#3326](https://github.com/argoproj/argo-rollouts/issues/3326))
* bump notification engine lib ([#3327](https://github.com/argoproj/argo-rollouts/issues/3327))
* change controller's deploy strategy to RollingUpdate due to leader election ([#3334](https://github.com/argoproj/argo-rollouts/issues/3334))
* Add exception to `requireCanaryStableServices` to disable validation when using the `hashicorp/consul` plugin ([#3339](https://github.com/argoproj/argo-rollouts/issues/3339))
* Update notifications engine to 7a06976 ([#3384](https://github.com/argoproj/argo-rollouts/issues/3384))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.30.4 to 1.30.5 ([#3491](https://github.com/argoproj/argo-rollouts/issues/3491))
* **deps:** bump golang.org/x/oauth2 from 0.17.0 to 0.18.0 ([#3422](https://github.com/argoproj/argo-rollouts/issues/3422))
* **deps:** bump softprops/action-gh-release from 2.0.3 to 2.0.4 ([#3442](https://github.com/argoproj/argo-rollouts/issues/3442))
* **deps:** bump softprops/action-gh-release from 2.0.2 to 2.0.3 ([#3440](https://github.com/argoproj/argo-rollouts/issues/3440))
* **deps:** bump softprops/action-gh-release from 1 to 2 ([#3438](https://github.com/argoproj/argo-rollouts/issues/3438))
* **deps:** bump docker/build-push-action from 5.1.0 to 5.2.0 ([#3439](https://github.com/argoproj/argo-rollouts/issues/3439))
* **deps:** bump docker/setup-buildx-action from 3.1.0 to 3.2.0 ([#3449](https://github.com/argoproj/argo-rollouts/issues/3449))
* **deps:** bump google.golang.org/grpc from 1.62.0 to 1.62.1 ([#3426](https://github.com/argoproj/argo-rollouts/issues/3426))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.4 to 1.27.5 ([#3421](https://github.com/argoproj/argo-rollouts/issues/3421))
* **deps:** bump github.com/stretchr/testify from 1.8.4 to 1.9.0 ([#3419](https://github.com/argoproj/argo-rollouts/issues/3419))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.0 to 1.27.4 ([#3410](https://github.com/argoproj/argo-rollouts/issues/3410))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.27.0 to 1.30.1 ([#3399](https://github.com/argoproj/argo-rollouts/issues/3399))
* **deps:** bump google.golang.org/grpc from 1.61.0 to 1.62.0 ([#3404](https://github.com/argoproj/argo-rollouts/issues/3404))
* **deps:** bump docker/setup-buildx-action from 3.0.0 to 3.1.0 ([#3406](https://github.com/argoproj/argo-rollouts/issues/3406))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.33.0 to 1.36.1 ([#3400](https://github.com/argoproj/argo-rollouts/issues/3400))
* **deps:** bump codecov/codecov-action from 4.0.1 to 4.1.0 ([#3403](https://github.com/argoproj/argo-rollouts/issues/3403))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.30.1 to 1.30.3 ([#3447](https://github.com/argoproj/argo-rollouts/issues/3447))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.6 to 1.27.0 ([#3368](https://github.com/argoproj/argo-rollouts/issues/3368))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.32.2 to 1.33.0 ([#3363](https://github.com/argoproj/argo-rollouts/issues/3363))
* **deps:** bump docker/login-action from 3.0.0 to 3.1.0 ([#3443](https://github.com/argoproj/argo-rollouts/issues/3443))
* **deps:** bump golang.org/x/oauth2 from 0.16.0 to 0.17.0 ([#3357](https://github.com/argoproj/argo-rollouts/issues/3357))
* **deps:** bump golangci/golangci-lint-action from 3 to 4 ([#3359](https://github.com/argoproj/argo-rollouts/issues/3359))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.7 to 1.27.0 ([#3341](https://github.com/argoproj/argo-rollouts/issues/3341))
* **deps:** bump peter-evans/create-pull-request from 5 to 6 ([#3342](https://github.com/argoproj/argo-rollouts/issues/3342))
* **deps:** bump sigstore/cosign-installer from 3.3.0 to 3.4.0 ([#3343](https://github.com/argoproj/argo-rollouts/issues/3343))
* **deps:** bump codecov/codecov-action from 3.1.5 to 4.0.1 ([#3347](https://github.com/argoproj/argo-rollouts/issues/3347))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.8.1 to 5.9.0 ([#3335](https://github.com/argoproj/argo-rollouts/issues/3335))
* **deps:** bump docker/build-push-action from 5.2.0 to 5.3.0 ([#3448](https://github.com/argoproj/argo-rollouts/issues/3448))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.5 to 1.26.6 ([#3322](https://github.com/argoproj/argo-rollouts/issues/3322))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.8.0 to 5.8.1 ([#3312](https://github.com/argoproj/argo-rollouts/issues/3312))
* **deps:** bump codecov/codecov-action from 3.1.4 to 3.1.5 ([#3330](https://github.com/argoproj/argo-rollouts/issues/3330))
* **deps:** bump slsa-framework/slsa-github-generator from 1.9.0 to 1.9.1 ([#3456](https://github.com/argoproj/argo-rollouts/issues/3456))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.36.1 to 1.36.3 ([#3452](https://github.com/argoproj/argo-rollouts/issues/3452))
* **deps:** bump google.golang.org/grpc from 1.60.1 to 1.61.0 ([#3325](https://github.com/argoproj/argo-rollouts/issues/3325))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.4 to 1.26.5 ([#3319](https://github.com/argoproj/argo-rollouts/issues/3319))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.3 to 1.26.4 ([#3313](https://github.com/argoproj/argo-rollouts/issues/3313))
* **deps:** bump actions/cache from 3 to 4 ([#3315](https://github.com/argoproj/argo-rollouts/issues/3315))
* **deps:** bump slsa-framework/slsa-github-generator from 1.9.1 to 1.10.0 ([#3462](https://github.com/argoproj/argo-rollouts/issues/3462))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.7.0 to 5.8.0 ([#3309](https://github.com/argoproj/argo-rollouts/issues/3309))
* **deps:** bump golang.org/x/oauth2 from 0.15.0 to 0.16.0 ([#3294](https://github.com/argoproj/argo-rollouts/issues/3294))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.32.1 to 1.32.2 ([#3288](https://github.com/argoproj/argo-rollouts/issues/3288))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.2 to 1.26.3 ([#3289](https://github.com/argoproj/argo-rollouts/issues/3289))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.6 to 1.26.7 ([#3290](https://github.com/argoproj/argo-rollouts/issues/3290))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.24.0 to 1.24.1 ([#3291](https://github.com/argoproj/argo-rollouts/issues/3291))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.30.3 to 1.30.4 ([#3461](https://github.com/argoproj/argo-rollouts/issues/3461))
* **deps:** bump google.golang.org/protobuf from 1.31.0 to 1.32.0 ([#3273](https://github.com/argoproj/argo-rollouts/issues/3273))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.1 to 1.26.2 ([#3268](https://github.com/argoproj/argo-rollouts/issues/3268))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.5 to 1.26.6 ([#3269](https://github.com/argoproj/argo-rollouts/issues/3269))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.32.0 to 1.32.1 ([#3270](https://github.com/argoproj/argo-rollouts/issues/3270))
* **deps:** bump google.golang.org/grpc from 1.60.0 to 1.60.1 ([#3260](https://github.com/argoproj/argo-rollouts/issues/3260))
* **deps:** bump github/codeql-action from 2 to 3 ([#3252](https://github.com/argoproj/argo-rollouts/issues/3252))
* **deps:** bump actions/upload-artifact from 3 to 4 ([#3255](https://github.com/argoproj/argo-rollouts/issues/3255))
* **deps:** bump sigstore/cosign-installer from 3.2.0 to 3.3.0 ([#3245](https://github.com/argoproj/argo-rollouts/issues/3245))
* **deps:** bump google.golang.org/grpc from 1.59.0 to 1.60.0 ([#3246](https://github.com/argoproj/argo-rollouts/issues/3246))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.26.0 to 1.26.1 ([#3241](https://github.com/argoproj/argo-rollouts/issues/3241))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.4 to 1.26.5 ([#3240](https://github.com/argoproj/argo-rollouts/issues/3240))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.31.4 to 1.32.0 ([#3239](https://github.com/argoproj/argo-rollouts/issues/3239))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.25.12 to 1.26.0 ([#3236](https://github.com/argoproj/argo-rollouts/issues/3236))
* **deps:** bump codecov/codecov-action from 4.1.0 to 4.1.1 ([#3476](https://github.com/argoproj/argo-rollouts/issues/3476))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 from 2.12.4 to 2.13.0 ([#3217](https://github.com/argoproj/argo-rollouts/issues/3217))
* **deps:** bump actions/stale from 8 to 9 ([#3232](https://github.com/argoproj/argo-rollouts/issues/3232))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.31.3 to 1.31.4 ([#3235](https://github.com/argoproj/argo-rollouts/issues/3235))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.3 to 1.26.4 ([#3234](https://github.com/argoproj/argo-rollouts/issues/3234))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.25.11 to 1.25.12 ([#3230](https://github.com/argoproj/argo-rollouts/issues/3230))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.31.2 to 1.31.3 ([#3226](https://github.com/argoproj/argo-rollouts/issues/3226))
* **deps:** bump actions/setup-python from 4 to 5 ([#3227](https://github.com/argoproj/argo-rollouts/issues/3227))
* **deps:** bump actions/setup-go from 4.1.0 to 5.0.0 ([#3228](https://github.com/argoproj/argo-rollouts/issues/3228))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.2 to 1.26.3 ([#3229](https://github.com/argoproj/argo-rollouts/issues/3229))
* **deps:** Bump k8s dependencies to v1.26.11 ([#3211](https://github.com/argoproj/argo-rollouts/issues/3211))
* **deps:** bump argo-ui and fix browser console errors ([#3212](https://github.com/argoproj/argo-rollouts/issues/3212))
* **deps:** bump docker/build-push-action from 5.0.0 to 5.1.0 ([#3178](https://github.com/argoproj/argo-rollouts/issues/3178))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.25.10 to 1.25.11 ([#3206](https://github.com/argoproj/argo-rollouts/issues/3206))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.26.1 to 1.26.2 ([#3207](https://github.com/argoproj/argo-rollouts/issues/3207))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.31.1 to 1.31.2 ([#3208](https://github.com/argoproj/argo-rollouts/issues/3208))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.30.5 to 1.31.1 ([#3201](https://github.com/argoproj/argo-rollouts/issues/3201))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.25.2 to 1.26.1 ([#3203](https://github.com/argoproj/argo-rollouts/issues/3203))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.25.8 to 1.25.10 ([#3204](https://github.com/argoproj/argo-rollouts/issues/3204))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.25.5 to 1.25.8 ([#3191](https://github.com/argoproj/argo-rollouts/issues/3191))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.24.3 to 1.25.2 ([#3192](https://github.com/argoproj/argo-rollouts/issues/3192))
* **deps:** bump golang.org/x/oauth2 from 0.13.0 to 0.15.0 ([#3187](https://github.com/argoproj/argo-rollouts/issues/3187))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.30.3 to 1.30.5 ([#3193](https://github.com/argoproj/argo-rollouts/issues/3193))
* **deps:** bump github.com/antonmedv/expr from 1.15.4 to 1.15.5 ([#3186](https://github.com/argoproj/argo-rollouts/issues/3186))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.30.1 to 1.30.3 ([#3179](https://github.com/argoproj/argo-rollouts/issues/3179))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.24.0 to 1.24.3 ([#3180](https://github.com/argoproj/argo-rollouts/issues/3180))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 from 2.12.3 to 2.12.4 ([#3150](https://github.com/argoproj/argo-rollouts/issues/3150))
* **deps:** bump github.com/antonmedv/expr from 1.15.3 to 1.15.4 ([#3184](https://github.com/argoproj/argo-rollouts/issues/3184))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.23.0 to 1.25.5 ([#3183](https://github.com/argoproj/argo-rollouts/issues/3183))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.30.0 to 1.30.1 ([#3166](https://github.com/argoproj/argo-rollouts/issues/3166))
* **deps:** bump github.com/hashicorp/go-plugin from 1.5.2 to 1.6.0 ([#3167](https://github.com/argoproj/argo-rollouts/issues/3167))
* **deps:** update golang to 1.21 ([#3482](https://github.com/argoproj/argo-rollouts/issues/3482))
* **deps:** bump github.com/bombsimon/logrusr/v4 from 4.0.0 to 4.1.0 ([#3151](https://github.com/argoproj/argo-rollouts/issues/3151))
* **deps:** bump github.com/spf13/cobra from 1.7.0 to 1.8.0 ([#3152](https://github.com/argoproj/argo-rollouts/issues/3152))
* **deps:** bump sigstore/cosign-installer from 3.1.2 to 3.2.0 ([#3158](https://github.com/argoproj/argo-rollouts/issues/3158))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.22.0 to 1.23.0 ([#3161](https://github.com/argoproj/argo-rollouts/issues/3161))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.5 to 1.27.9 ([#3469](https://github.com/argoproj/argo-rollouts/issues/3469))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.28.0 to 1.30.0 ([#3144](https://github.com/argoproj/argo-rollouts/issues/3144))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.22.0 to 1.24.0 ([#3143](https://github.com/argoproj/argo-rollouts/issues/3143))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.20.0 to 1.22.0 ([#3149](https://github.com/argoproj/argo-rollouts/issues/3149))
* **deps:** bump google.golang.org/protobuf from 1.32.0 to 1.33.0 ([#3429](https://github.com/argoproj/argo-rollouts/issues/3429))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.19.1 to 1.20.0 ([#3135](https://github.com/argoproj/argo-rollouts/issues/3135))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.21.2 to 1.22.0 ([#3136](https://github.com/argoproj/argo-rollouts/issues/3136))
* **deps:** bump sigs.k8s.io/yaml from 1.3.0 to 1.4.0 ([#3122](https://github.com/argoproj/argo-rollouts/issues/3122))
* **deps:** bump google.golang.org/grpc from 1.58.3 to 1.59.0 ([#3113](https://github.com/argoproj/argo-rollouts/issues/3113))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.21.6 to 1.22.0 ([#3127](https://github.com/argoproj/argo-rollouts/issues/3127))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.19.0 to 1.19.1 ([#3123](https://github.com/argoproj/argo-rollouts/issues/3123))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.9 to 1.28.0 ([#3124](https://github.com/argoproj/argo-rollouts/issues/3124))
* **deps:** bump golang.org/x/oauth2 from 0.10.0 to 0.13.0 ([#3107](https://github.com/argoproj/argo-rollouts/issues/3107))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.45 to 1.19.0 ([#3109](https://github.com/argoproj/argo-rollouts/issues/3109))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.44 to 1.18.45 ([#3101](https://github.com/argoproj/argo-rollouts/issues/3101))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.21.4 to 1.21.6 ([#3100](https://github.com/argoproj/argo-rollouts/issues/3100))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.8 to 1.27.9 ([#3102](https://github.com/argoproj/argo-rollouts/issues/3102))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.21.1 to 1.21.2 ([#3103](https://github.com/argoproj/argo-rollouts/issues/3103))
* **deps:** bump github.com/aws/smithy-go from 1.20.1 to 1.20.2 ([#3488](https://github.com/argoproj/argo-rollouts/issues/3488))
* **deps:** bump google.golang.org/grpc from 1.58.2 to 1.58.3 ([#3098](https://github.com/argoproj/argo-rollouts/issues/3098))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.43 to 1.18.44 ([#3099](https://github.com/argoproj/argo-rollouts/issues/3099))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.21.0 to 1.21.1 ([#3085](https://github.com/argoproj/argo-rollouts/issues/3085))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.7 to 1.27.8 ([#3086](https://github.com/argoproj/argo-rollouts/issues/3086))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.42 to 1.18.43 ([#3072](https://github.com/argoproj/argo-rollouts/issues/3072))
* **deps:** bump github.com/hashicorp/go-plugin from 1.5.1 to 1.5.2 ([#3056](https://github.com/argoproj/argo-rollouts/issues/3056))
* **deps:** bump github.com/prometheus/common from 0.42.0 to 0.51.1 ([#3468](https://github.com/argoproj/argo-rollouts/issues/3468))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.41 to 1.18.42 ([#3055](https://github.com/argoproj/argo-rollouts/issues/3055))
* **deps:** bump github.com/antonmedv/expr from 1.15.2 to 1.15.3 ([#3046](https://github.com/argoproj/argo-rollouts/issues/3046))
* **deps:** bump docker/setup-qemu-action from 2.2.0 to 3.0.0 ([#3031](https://github.com/argoproj/argo-rollouts/issues/3031))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.39 to 1.18.41 ([#3047](https://github.com/argoproj/argo-rollouts/issues/3047))
* **deps:** bump google.golang.org/grpc from 1.58.0 to 1.58.2 ([#3050](https://github.com/argoproj/argo-rollouts/issues/3050))
* **deps:** bump google.golang.org/grpc from 1.57.0 to 1.58.0 ([#3023](https://github.com/argoproj/argo-rollouts/issues/3023))
* **deps:** bump github.com/evanphx/json-patch/v5 from 5.6.0 to 5.7.0 ([#3030](https://github.com/argoproj/argo-rollouts/issues/3030))
* **deps:** bump docker/metadata-action from 4 to 5 ([#3032](https://github.com/argoproj/argo-rollouts/issues/3032))
* **deps:** bump docker/build-push-action from 4.1.1 to 5.0.0 ([#3033](https://github.com/argoproj/argo-rollouts/issues/3033))
* **deps:** bump docker/setup-buildx-action from 2.10.0 to 3.0.0 ([#3034](https://github.com/argoproj/argo-rollouts/issues/3034))
* **deps:** bump docker/login-action from 2.2.0 to 3.0.0 ([#3035](https://github.com/argoproj/argo-rollouts/issues/3035))
* **deps:** bump github.com/antonmedv/expr from 1.15.1 to 1.15.2 ([#3036](https://github.com/argoproj/argo-rollouts/issues/3036))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.26.0 to 1.26.1 ([#3490](https://github.com/argoproj/argo-rollouts/issues/3490))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.21.3 to 1.21.4 ([#3025](https://github.com/argoproj/argo-rollouts/issues/3025))
* **deps:** bump github.com/hashicorp/go-plugin from 1.5.0 to 1.5.1 ([#3017](https://github.com/argoproj/argo-rollouts/issues/3017))
* **deps:** bump github.com/antonmedv/expr from 1.13.0 to 1.15.1 ([#3024](https://github.com/argoproj/argo-rollouts/issues/3024))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.38 to 1.18.39 ([#3018](https://github.com/argoproj/argo-rollouts/issues/3018))
* **deps:** bump actions/checkout from 3 to 4 ([#3012](https://github.com/argoproj/argo-rollouts/issues/3012))
* **deps:** bump sigstore/cosign-installer from 3.1.1 to 3.1.2 ([#3011](https://github.com/argoproj/argo-rollouts/issues/3011))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.37 to 1.18.38 ([#3002](https://github.com/argoproj/argo-rollouts/issues/3002))
* **deps:** bump github.com/hashicorp/go-plugin from 1.4.10 to 1.5.0 ([#2995](https://github.com/argoproj/argo-rollouts/issues/2995))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.36.3 to 1.37.0 ([#3489](https://github.com/argoproj/argo-rollouts/issues/3489))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.27.9 to 1.27.10 ([#3492](https://github.com/argoproj/argo-rollouts/issues/3492))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.6 to 1.27.7 ([#2990](https://github.com/argoproj/argo-rollouts/issues/2990))
* **deps:** bump docker/setup-buildx-action from 2.9.1 to 2.10.0 ([#2994](https://github.com/argoproj/argo-rollouts/issues/2994))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.21.0 to 1.21.3 ([#2977](https://github.com/argoproj/argo-rollouts/issues/2977))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.36 to 1.18.37 ([#2984](https://github.com/argoproj/argo-rollouts/issues/2984))
* **deps:** bump slsa-framework/slsa-github-generator from 1.8.0 to 1.9.0 ([#2983](https://github.com/argoproj/argo-rollouts/issues/2983))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.33 to 1.18.36 ([#2978](https://github.com/argoproj/argo-rollouts/issues/2978))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.2 to 1.27.6 ([#2979](https://github.com/argoproj/argo-rollouts/issues/2979))

### Docs

* more best practices ([#3484](https://github.com/argoproj/argo-rollouts/issues/3484))
* typo in BlueGreen ([#3463](https://github.com/argoproj/argo-rollouts/issues/3463))
* minor readability on migration ([#3427](https://github.com/argoproj/argo-rollouts/issues/3427))
* added Consul plugin support to website ([#3362](https://github.com/argoproj/argo-rollouts/issues/3362))
* Update shell autocompletion instructions ([#3377](https://github.com/argoproj/argo-rollouts/issues/3377))
* Update Changelog ([#3365](https://github.com/argoproj/argo-rollouts/issues/3365))
* Guides for popular use-cases ([#3346](https://github.com/argoproj/argo-rollouts/issues/3346))
* Update Changelog ([#3328](https://github.com/argoproj/argo-rollouts/issues/3328))
* Fixed the key for headers in prometheus based argo analysis ([#3306](https://github.com/argoproj/argo-rollouts/issues/3306))
* mention archival of the SMI spec ([#3263](https://github.com/argoproj/argo-rollouts/issues/3263))
* Update Changelog ([#3244](https://github.com/argoproj/argo-rollouts/issues/3244))
* Update Changelog ([#3214](https://github.com/argoproj/argo-rollouts/issues/3214))
* Update Changelog ([#2952](https://github.com/argoproj/argo-rollouts/issues/2952))
* fix typo in smi.md ([#3160](https://github.com/argoproj/argo-rollouts/issues/3160))
* Update Changelog ([#3148](https://github.com/argoproj/argo-rollouts/issues/3148))
* add Gateway-API integration information to README.md ([#2985](https://github.com/argoproj/argo-rollouts/issues/2985))
* add CONTRIBUTING.md at root of repo, directing to docs/ ([#3121](https://github.com/argoproj/argo-rollouts/issues/3121))
* Ensure image not present between incomplete sentence. ([#3079](https://github.com/argoproj/argo-rollouts/issues/3079))
* clarify external clusters ([#3058](https://github.com/argoproj/argo-rollouts/issues/3058))
* Update Changelog ([#3021](https://github.com/argoproj/argo-rollouts/issues/3021))
* replace `patchesStrategicMerge` with `patches` in tests/docs ([#3010](https://github.com/argoproj/argo-rollouts/issues/3010))
* update all ingress objects to networking.k8s.io/v1 ([#3005](https://github.com/argoproj/argo-rollouts/issues/3005))
* Remove rogue apostrophe in features/analysis.md ([#3001](https://github.com/argoproj/argo-rollouts/issues/3001))
* add contour integration information to README.md ([#2980](https://github.com/argoproj/argo-rollouts/issues/2980))
* **analysis:** Add note about availability of new datadog v2 functionality ([#3131](https://github.com/argoproj/argo-rollouts/issues/3131))
* **deps:** Specify minimum kustomize version ([#3199](https://github.com/argoproj/argo-rollouts/issues/3199))

### Feat

* Reference AnalysisTemplates inside an AnalysisTemplate ([#3353](https://github.com/argoproj/argo-rollouts/issues/3353))
* add command args for plugin ([#2992](https://github.com/argoproj/argo-rollouts/issues/2992))
* expose secrets for notification templates ([#3455](https://github.com/argoproj/argo-rollouts/issues/3455)) ([#3466](https://github.com/argoproj/argo-rollouts/issues/3466))
* ping pong support for istio ([#3371](https://github.com/argoproj/argo-rollouts/issues/3371))
* display init container images on the rollout dashboard ([#3473](https://github.com/argoproj/argo-rollouts/issues/3473))
* add Analysis run to rollout  notifications ([#3296](https://github.com/argoproj/argo-rollouts/issues/3296))
* add the max traffic weight support for the traffic routing (nginx/plugins). ([#3215](https://github.com/argoproj/argo-rollouts/issues/3215))
* allow analysis run to use separate kubeconfig for jobs ([#3350](https://github.com/argoproj/argo-rollouts/issues/3350))
* Support AnalysisRunMetadata and Dryrun for experiments via Rollout ([#3213](https://github.com/argoproj/argo-rollouts/issues/3213))
* allow setting traefik versions ([#3348](https://github.com/argoproj/argo-rollouts/issues/3348))
* support ability to run only the analysis controller ([#3336](https://github.com/argoproj/argo-rollouts/issues/3336))
* Support OAuth2 for prometheus and web providers ([#3038](https://github.com/argoproj/argo-rollouts/issues/3038))
* Add support for aggregator type in DataDog metric provider  ([#3293](https://github.com/argoproj/argo-rollouts/issues/3293))
* add analysis modal ([#3174](https://github.com/argoproj/argo-rollouts/issues/3174))
* automatically scale down Deployment after migrating to Rollout ([#3111](https://github.com/argoproj/argo-rollouts/issues/3111))
* Rollouts UI List View Refresh ([#3118](https://github.com/argoproj/argo-rollouts/issues/3118))
* **analysis:** add ttlStrategy on AnalysisRun for garbage collecting stale AnalysisRun automatically ([#3324](https://github.com/argoproj/argo-rollouts/issues/3324))
* **dashboard:** improve pods visibility ([#3483](https://github.com/argoproj/argo-rollouts/issues/3483))
* **trafficrouting:** use values array for multiple accepted values under same header name ([#2974](https://github.com/argoproj/argo-rollouts/issues/2974))

### Fix

* set formatter for klog logger ([#3493](https://github.com/argoproj/argo-rollouts/issues/3493))
* fix the issue that when max weight is 100000000, and the replicas> 20,  the trafficWeightToReplicas will return negative value. ([#3474](https://github.com/argoproj/argo-rollouts/issues/3474))
* analysis step should be ignored after promote ([#3016](https://github.com/argoproj/argo-rollouts/issues/3016))
* job metrics owner ref when using custom job kubeconfig/ns ([#3425](https://github.com/argoproj/argo-rollouts/issues/3425))
* Add the GOPATH to the go-to-protobuf command ([#3022](https://github.com/argoproj/argo-rollouts/issues/3022))
* prevent hot loop when fully promoted rollout is aborted ([#3064](https://github.com/argoproj/argo-rollouts/issues/3064))
* include the correct response error in the plugin init error message ([#3388](https://github.com/argoproj/argo-rollouts/issues/3388))
* append weighted destination only when weight is mentioned  ([#2734](https://github.com/argoproj/argo-rollouts/issues/2734))
* stuck rollout when 2nd deployment happens before 1st finishes ([#3354](https://github.com/argoproj/argo-rollouts/issues/3354))
* do not require pod readiness when switching desired service selector on abort ([#3338](https://github.com/argoproj/argo-rollouts/issues/3338))
* log rs name when update fails ([#3318](https://github.com/argoproj/argo-rollouts/issues/3318))
* keep rs inormer updated upon updating labels and annotations ([#3321](https://github.com/argoproj/argo-rollouts/issues/3321))
* updates to replicas and pod template at the same time causes rollout to get stuck ([#3272](https://github.com/argoproj/argo-rollouts/issues/3272))
* canary step analysis run wasn't terminated as keep running after promote action being called. Fixes [#3220](https://github.com/argoproj/argo-rollouts/issues/3220) ([#3221](https://github.com/argoproj/argo-rollouts/issues/3221))
* make sure we use the updated rs when we write back to informer ([#3237](https://github.com/argoproj/argo-rollouts/issues/3237))
* conflict on updates to replicaset revision ([#3216](https://github.com/argoproj/argo-rollouts/issues/3216))
* rollouts getting stuck due to bad rs informer updates ([#3200](https://github.com/argoproj/argo-rollouts/issues/3200))
* missing notification on error ([#3076](https://github.com/argoproj/argo-rollouts/issues/3076))
* istio destionationrule subsets enforcement ([#3126](https://github.com/argoproj/argo-rollouts/issues/3126))
* docs require build.os to be defined ([#3133](https://github.com/argoproj/argo-rollouts/issues/3133))
* rollback to stable with dynamicStableScale could overwhelm stable pods ([#3077](https://github.com/argoproj/argo-rollouts/issues/3077))
* inopportune scaling events would lose some status fields ([#3060](https://github.com/argoproj/argo-rollouts/issues/3060))
* codegen was missed ([#3104](https://github.com/argoproj/argo-rollouts/issues/3104))
* keep rs informer updated ([#3091](https://github.com/argoproj/argo-rollouts/issues/3091))
* bump notification-engine to fix double send on self server notifications ([#3095](https://github.com/argoproj/argo-rollouts/issues/3095))
* revert repo change to expr ([#3094](https://github.com/argoproj/argo-rollouts/issues/3094))
* Replace antonmedv/expr with expr-lang/expr ([#3090](https://github.com/argoproj/argo-rollouts/issues/3090))
* Revert "fix: istio destionationrule subsets enforcement ([#3126](https://github.com/argoproj/argo-rollouts/issues/3126))" ([#3147](https://github.com/argoproj/argo-rollouts/issues/3147))
* sync notification controller configmaps/secrets first ([#3075](https://github.com/argoproj/argo-rollouts/issues/3075))
* **controller:** don't timeout rollout when still waiting for scale down delay ([#3417](https://github.com/argoproj/argo-rollouts/issues/3417))
* **controller:** treat spec.canary.analysis.template empty list as spec.canary.analysis not set ([#3446](https://github.com/argoproj/argo-rollouts/issues/3446))
* **controller:** prevent negative vsvc weights on a replica scaledown following a canary abort for istio trafficrouting ([#3467](https://github.com/argoproj/argo-rollouts/issues/3467))
* **controller:** rollback should skip all steps to active rs within RollbackWindow ([#2953](https://github.com/argoproj/argo-rollouts/issues/2953))
* **controller:** typo fix ("Secrete" -> "Secret") in secret informer ([#2965](https://github.com/argoproj/argo-rollouts/issues/2965))
* **metricprovider:** support Datadog v2 API Fixes [#2813](https://github.com/argoproj/argo-rollouts/issues/2813) ([#2997](https://github.com/argoproj/argo-rollouts/issues/2997))

### Refactor

* rename interface{} => any ([#3000](https://github.com/argoproj/argo-rollouts/issues/3000))

### Test

* add unit tests for maxSurge=0, replicas=1 ([#3375](https://github.com/argoproj/argo-rollouts/issues/3375))


<a name="v1.6.6"></a>
## [v1.6.6](https://github.com/argoproj/argo-rollouts/compare/v1.6.5...v1.6.6) (2024-02-12)

### Fix

* stuck rollout when 2nd deployment happens before 1st finishes ([#3354](https://github.com/argoproj/argo-rollouts/issues/3354))
* do not require pod readiness when switching desired service selector on abort ([#3338](https://github.com/argoproj/argo-rollouts/issues/3338))


<a name="v1.6.5"></a>
## [v1.6.5](https://github.com/argoproj/argo-rollouts/compare/v1.6.4...v1.6.5) (2024-01-25)

### Chore

* add logging context around replicaset updates ([#3326](https://github.com/argoproj/argo-rollouts/issues/3326))
* remove year from codegen license  ([#3282](https://github.com/argoproj/argo-rollouts/issues/3282))

### Fix

* log rs name when update fails ([#3318](https://github.com/argoproj/argo-rollouts/issues/3318))
* keep rs inormer updated upon updating labels and annotations ([#3321](https://github.com/argoproj/argo-rollouts/issues/3321))
* updates to replicas and pod template at the same time causes rollout to get stuck ([#3272](https://github.com/argoproj/argo-rollouts/issues/3272))


<a name="v1.6.4"></a>
## [v1.6.4](https://github.com/argoproj/argo-rollouts/compare/v1.6.3...v1.6.4) (2023-12-08)

### Fix

* make sure we use the updated rs when we write back to informer ([#3237](https://github.com/argoproj/argo-rollouts/issues/3237))
* conflict on updates to replicaset revision ([#3216](https://github.com/argoproj/argo-rollouts/issues/3216))


<a name="v1.6.3"></a>
## [v1.6.3](https://github.com/argoproj/argo-rollouts/compare/v1.6.2...v1.6.3) (2023-12-04)

### Build

* **deps:** always resolve momentjs version 2.29.4 ([#3182](https://github.com/argoproj/argo-rollouts/issues/3182))

### Fix

* rollouts getting stuck due to bad rs informer updates ([#3200](https://github.com/argoproj/argo-rollouts/issues/3200))


<a name="v1.6.2"></a>
## [v1.6.2](https://github.com/argoproj/argo-rollouts/compare/v1.6.1...v1.6.2) (2023-11-02)

### Fix

* Revert "fix: istio destionationrule subsets enforcement ([#3126](https://github.com/argoproj/argo-rollouts/issues/3126))" ([#3147](https://github.com/argoproj/argo-rollouts/issues/3147))


<a name="v1.6.1"></a>
## [v1.6.1](https://github.com/argoproj/argo-rollouts/compare/v1.6.0...v1.6.1) (2023-11-01)

### Chore

* upgrade cosign ([#3139](https://github.com/argoproj/argo-rollouts/issues/3139))
* add missing rollout fields ([#3062](https://github.com/argoproj/argo-rollouts/issues/3062))
* change file name for readthedocs compatibility ([#2999](https://github.com/argoproj/argo-rollouts/issues/2999))

### Fix

* istio destionationrule subsets enforcement ([#3126](https://github.com/argoproj/argo-rollouts/issues/3126))
* docs require build.os to be defined ([#3133](https://github.com/argoproj/argo-rollouts/issues/3133))
* inopportune scaling events would lose some status fields ([#3060](https://github.com/argoproj/argo-rollouts/issues/3060))
* rollback to stable with dynamicStableScale could overwhelm stable pods ([#3077](https://github.com/argoproj/argo-rollouts/issues/3077))
* prevent hot loop when fully promoted rollout is aborted ([#3064](https://github.com/argoproj/argo-rollouts/issues/3064))
* keep rs informer updated ([#3091](https://github.com/argoproj/argo-rollouts/issues/3091))
* bump notification-engine to fix double send on self server notifications ([#3095](https://github.com/argoproj/argo-rollouts/issues/3095))
* sync notification controller configmaps/secrets first ([#3075](https://github.com/argoproj/argo-rollouts/issues/3075))
* missing notification on error ([#3076](https://github.com/argoproj/argo-rollouts/issues/3076))


<a name="v1.6.0"></a>
## [v1.6.0](https://github.com/argoproj/argo-rollouts/compare/v1.6.0-rc1...v1.6.0) (2023-09-05)

### Chore

* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.20.2 to 1.21.0 ([#2950](https://github.com/argoproj/argo-rollouts/issues/2950))
* **deps:** bump github.com/antonmedv/expr from 1.12.7 to 1.13.0 ([#2951](https://github.com/argoproj/argo-rollouts/issues/2951))

### Docs

* update supported k8s version ([#2949](https://github.com/argoproj/argo-rollouts/issues/2949))

### Fix

* analysis step should be ignored after promote ([#3016](https://github.com/argoproj/argo-rollouts/issues/3016))
* **controller:** rollback should skip all steps to active rs within RollbackWindow ([#2953](https://github.com/argoproj/argo-rollouts/issues/2953))
* **controller:** typo fix ("Secrete" -> "Secret") in secret informer ([#2965](https://github.com/argoproj/argo-rollouts/issues/2965))


<a name="v1.6.0-rc1"></a>
## [v1.6.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.5.1...v1.6.0-rc1) (2023-08-10)

### Chore

* quote golang version string to not use go 1.2.2 ([#2915](https://github.com/argoproj/argo-rollouts/issues/2915))
* bump gotestsum and fix flakey test causing nil channel send ([#2934](https://github.com/argoproj/argo-rollouts/issues/2934))
* Update test and related docs for plugin name standard ([#2728](https://github.com/argoproj/argo-rollouts/issues/2728))
* bump k8s deps to v0.25.8 ([#2712](https://github.com/argoproj/argo-rollouts/issues/2712))
* add zachaller as lead in owers file ([#2759](https://github.com/argoproj/argo-rollouts/issues/2759))
* add unit test ([#2798](https://github.com/argoproj/argo-rollouts/issues/2798))
* add make help cmd ([#2854](https://github.com/argoproj/argo-rollouts/issues/2854))
* Add tests for pause functionality in rollout package ([#2772](https://github.com/argoproj/argo-rollouts/issues/2772))
* bump golang to 1.20 ([#2910](https://github.com/argoproj/argo-rollouts/issues/2910))
* **deps:** bump actions/setup-go from 4.0.1 to 4.1.0 ([#2947](https://github.com/argoproj/argo-rollouts/issues/2947))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.30 to 1.18.31 ([#2924](https://github.com/argoproj/argo-rollouts/issues/2924))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.29 to 1.18.30 ([#2919](https://github.com/argoproj/argo-rollouts/issues/2919))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.19.0 to 1.19.1 ([#2920](https://github.com/argoproj/argo-rollouts/issues/2920))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.26.3 to 1.27.0 ([#2922](https://github.com/argoproj/argo-rollouts/issues/2922))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.31 to 1.18.32 ([#2928](https://github.com/argoproj/argo-rollouts/issues/2928))
* **deps:** bump google.golang.org/grpc from 1.56.2 to 1.57.0 ([#2908](https://github.com/argoproj/argo-rollouts/issues/2908))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.28 to 1.18.29 ([#2907](https://github.com/argoproj/argo-rollouts/issues/2907))
* **deps:** bump github.com/antonmedv/expr from 1.12.6 to 1.12.7 ([#2894](https://github.com/argoproj/argo-rollouts/issues/2894))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.26.2 to 1.26.3 ([#2884](https://github.com/argoproj/argo-rollouts/issues/2884))
* **deps:** bump docker/setup-qemu-action from 2.1.0 to 2.2.0 ([#2878](https://github.com/argoproj/argo-rollouts/issues/2878))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.27 to 1.18.28 ([#2883](https://github.com/argoproj/argo-rollouts/issues/2883))
* **deps:** bump slsa-framework/slsa-github-generator from 1.6.0 to 1.7.0 ([#2880](https://github.com/argoproj/argo-rollouts/issues/2880))
* **deps:** bump actions/setup-go from 4.0.0 to 4.0.1 ([#2881](https://github.com/argoproj/argo-rollouts/issues/2881))
* **deps:** bump docker/setup-buildx-action from 2.5.0 to 2.9.1 ([#2879](https://github.com/argoproj/argo-rollouts/issues/2879))
* **deps:** bump docker/login-action from 2.1.0 to 2.2.0 ([#2877](https://github.com/argoproj/argo-rollouts/issues/2877))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.13 to 1.19.14 ([#2886](https://github.com/argoproj/argo-rollouts/issues/2886))
* **deps:** bump github.com/antonmedv/expr from 1.12.5 to 1.12.6 ([#2882](https://github.com/argoproj/argo-rollouts/issues/2882))
* **deps:** bump google.golang.org/grpc from 1.56.1 to 1.56.2 ([#2872](https://github.com/argoproj/argo-rollouts/issues/2872))
* **deps:** bump sigstore/cosign-installer from 3.1.0 to 3.1.1 ([#2860](https://github.com/argoproj/argo-rollouts/issues/2860))
* **deps:** bump google.golang.org/protobuf from 1.30.0 to 1.31.0 ([#2859](https://github.com/argoproj/argo-rollouts/issues/2859))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.0 to 1.27.1 ([#2927](https://github.com/argoproj/argo-rollouts/issues/2927))
* **deps:** bump google.golang.org/grpc from 1.55.0 to 1.56.1 ([#2856](https://github.com/argoproj/argo-rollouts/issues/2856))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.14 to 1.20.1 ([#2926](https://github.com/argoproj/argo-rollouts/issues/2926))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.12 to 1.19.13 ([#2847](https://github.com/argoproj/argo-rollouts/issues/2847))
* **deps:** bump actions/setup-go from 3.5.0 to 4.0.1 ([#2849](https://github.com/argoproj/argo-rollouts/issues/2849))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.26 to 1.18.27 ([#2844](https://github.com/argoproj/argo-rollouts/issues/2844))
* **deps:** bump github.com/prometheus/client_golang from 1.15.1 to 1.16.0 ([#2846](https://github.com/argoproj/argo-rollouts/issues/2846))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.26.1 to 1.26.2 ([#2848](https://github.com/argoproj/argo-rollouts/issues/2848))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.11 to 1.19.12 ([#2839](https://github.com/argoproj/argo-rollouts/issues/2839))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.26.0 to 1.26.1 ([#2840](https://github.com/argoproj/argo-rollouts/issues/2840))
* **deps:** bump sigstore/cosign-installer from 3.0.5 to 3.1.0 ([#2858](https://github.com/argoproj/argo-rollouts/issues/2858))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.25 to 1.18.26 ([#2841](https://github.com/argoproj/argo-rollouts/issues/2841))
* **deps:** bump docker/build-push-action from 4.0.0 to 4.1.0 ([#2832](https://github.com/argoproj/argo-rollouts/issues/2832))
* **deps:** bump github.com/sirupsen/logrus from 1.9.2 to 1.9.3 ([#2821](https://github.com/argoproj/argo-rollouts/issues/2821))
* **deps:** bump github.com/hashicorp/go-plugin from 1.4.9 to 1.4.10 ([#2822](https://github.com/argoproj/argo-rollouts/issues/2822))
* **deps:** bump github.com/stretchr/testify from 1.8.3 to 1.8.4 ([#2817](https://github.com/argoproj/argo-rollouts/issues/2817))
* **deps:** bump github.com/sirupsen/logrus from 1.9.1 to 1.9.2 ([#2789](https://github.com/argoproj/argo-rollouts/issues/2789))
* **deps:** bump github.com/stretchr/testify from 1.8.2 to 1.8.3 ([#2796](https://github.com/argoproj/argo-rollouts/issues/2796))
* **deps:** bump slsa-framework/slsa-github-generator from 1.7.0 to 1.8.0 ([#2936](https://github.com/argoproj/argo-rollouts/issues/2936))
* **deps:** bump sigstore/cosign-installer from 3.0.3 to 3.0.5 ([#2788](https://github.com/argoproj/argo-rollouts/issues/2788))
* **deps:** bump docker/build-push-action from 4.1.0 to 4.1.1 ([#2837](https://github.com/argoproj/argo-rollouts/issues/2837))
* **deps:** bump github.com/sirupsen/logrus from 1.9.0 to 1.9.1 ([#2784](https://github.com/argoproj/argo-rollouts/issues/2784))
* **deps:** bump codecov/codecov-action from 3.1.3 to 3.1.4 ([#2782](https://github.com/argoproj/argo-rollouts/issues/2782))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.24 to 1.18.25 ([#2770](https://github.com/argoproj/argo-rollouts/issues/2770))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.23 to 1.18.24 ([#2768](https://github.com/argoproj/argo-rollouts/issues/2768))
* **deps:** bump google.golang.org/grpc from 1.54.0 to 1.55.0 ([#2763](https://github.com/argoproj/argo-rollouts/issues/2763))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.22 to 1.18.23 ([#2756](https://github.com/argoproj/argo-rollouts/issues/2756))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.20.1 to 1.20.2 ([#2941](https://github.com/argoproj/argo-rollouts/issues/2941))
* **deps:** replace `github.com/ghodss/yaml` with `sigs.k8s.io/yaml` ([#2681](https://github.com/argoproj/argo-rollouts/issues/2681))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.10 to 1.26.0 ([#2755](https://github.com/argoproj/argo-rollouts/issues/2755))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.10 to 1.19.11 ([#2757](https://github.com/argoproj/argo-rollouts/issues/2757))
* **deps:** bump github.com/prometheus/client_golang from 1.15.0 to 1.15.1 ([#2754](https://github.com/argoproj/argo-rollouts/issues/2754))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.21 to 1.18.22 ([#2746](https://github.com/argoproj/argo-rollouts/issues/2746))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.9 to 1.25.10 ([#2745](https://github.com/argoproj/argo-rollouts/issues/2745))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.27.1 to 1.27.2 ([#2944](https://github.com/argoproj/argo-rollouts/issues/2944))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.9 to 1.19.10 ([#2747](https://github.com/argoproj/argo-rollouts/issues/2747))
* **deps:** bump codecov/codecov-action from 3.1.2 to 3.1.3 ([#2735](https://github.com/argoproj/argo-rollouts/issues/2735))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.32 to 1.18.33 ([#2943](https://github.com/argoproj/argo-rollouts/issues/2943))
* **deps:** bump github.com/prometheus/client_golang from 1.14.0 to 1.15.0 ([#2721](https://github.com/argoproj/argo-rollouts/issues/2721))
* **deps:** bump codecov/codecov-action from 3.1.1 to 3.1.2 ([#2711](https://github.com/argoproj/argo-rollouts/issues/2711))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.20 to 1.18.21 ([#2709](https://github.com/argoproj/argo-rollouts/issues/2709))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.8 to 1.19.9 ([#2708](https://github.com/argoproj/argo-rollouts/issues/2708))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.8 to 1.25.9 ([#2710](https://github.com/argoproj/argo-rollouts/issues/2710))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.19 to 1.18.20 ([#2705](https://github.com/argoproj/argo-rollouts/issues/2705))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.7 to 1.19.8 ([#2704](https://github.com/argoproj/argo-rollouts/issues/2704))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.17.7 to 1.17.8 ([#2703](https://github.com/argoproj/argo-rollouts/issues/2703))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.7 to 1.25.8 ([#2702](https://github.com/argoproj/argo-rollouts/issues/2702))
* **deps:** bump peter-evans/create-pull-request from 4 to 5 ([#2697](https://github.com/argoproj/argo-rollouts/issues/2697))
* **deps:** bump github.com/spf13/cobra from 1.6.1 to 1.7.0 ([#2698](https://github.com/argoproj/argo-rollouts/issues/2698))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 from 2.12.2 to 2.12.3 ([#2684](https://github.com/argoproj/argo-rollouts/issues/2684))

### Ci

* generate attestations during a release  ([#2785](https://github.com/argoproj/argo-rollouts/issues/2785))
* use keyless signing for main and release branches ([#2783](https://github.com/argoproj/argo-rollouts/issues/2783))

### Docs

* mirroring support in Traefik is not implemented yet ([#2904](https://github.com/argoproj/argo-rollouts/issues/2904))
* update contributions.md to include k3d as recommended cluster, add details on e2e test setup, and update kubectl install link. Fixes [#1750](https://github.com/argoproj/argo-rollouts/issues/1750) ([#1867](https://github.com/argoproj/argo-rollouts/issues/1867))
* fix minor mistakes in Migrating to Deployments ([#2270](https://github.com/argoproj/argo-rollouts/issues/2270))
* Update docs of Rollout spec to add active/previewMetadata ([#2833](https://github.com/argoproj/argo-rollouts/issues/2833))
* Update datadog.md - clarify formulas [#2813](https://github.com/argoproj/argo-rollouts/issues/2813) ([#2819](https://github.com/argoproj/argo-rollouts/issues/2819))
* support for Kong ingress ([#2820](https://github.com/argoproj/argo-rollouts/issues/2820))
* Fix AWS App Mesh getting started documentation to avoid connection pooling problems ([#2814](https://github.com/argoproj/argo-rollouts/issues/2814))
* Update Changelog ([#2807](https://github.com/argoproj/argo-rollouts/issues/2807))
* use correct capitalization for "Datadog" in navigation sidebar ([#2809](https://github.com/argoproj/argo-rollouts/issues/2809))
* Fix typo in header routing specification docs ([#2808](https://github.com/argoproj/argo-rollouts/issues/2808))
* support for Google Cloud Load balancers ([#2803](https://github.com/argoproj/argo-rollouts/issues/2803))
* Show how plugins are loaded ([#2801](https://github.com/argoproj/argo-rollouts/issues/2801))
* Add gateway API link, fix Contour plugin naming ([#2787](https://github.com/argoproj/argo-rollouts/issues/2787))
* Add some details around running locally to make things clearer new contributors ([#2786](https://github.com/argoproj/argo-rollouts/issues/2786))
* Add docs for Amazon Managed Prometheus ([#2777](https://github.com/argoproj/argo-rollouts/issues/2777))
* Update Changelog ([#2765](https://github.com/argoproj/argo-rollouts/issues/2765))
* copy argo cd docs drop down fix ([#2731](https://github.com/argoproj/argo-rollouts/issues/2731))
* Add contour trafficrouter plugin ([#2729](https://github.com/argoproj/argo-rollouts/issues/2729))
* fix link to plugins for traffic routers ([#2719](https://github.com/argoproj/argo-rollouts/issues/2719))
* Update Changelog ([#2683](https://github.com/argoproj/argo-rollouts/issues/2683))
* **analysis:** fix use stringData in the examples ([#2715](https://github.com/argoproj/argo-rollouts/issues/2715))
* **example:** Add example on how to execute subset of e2e tests ([#2867](https://github.com/argoproj/argo-rollouts/issues/2867))
* **example:** interval requires count ([#2690](https://github.com/argoproj/argo-rollouts/issues/2690))

### Feat

* Send informer add k8s event ([#2834](https://github.com/argoproj/argo-rollouts/issues/2834))
* enable self service notification support ([#2930](https://github.com/argoproj/argo-rollouts/issues/2930))
* support prometheus headers ([#2937](https://github.com/argoproj/argo-rollouts/issues/2937))
* Add insecure option for Prometheus. Fixes [#2913](https://github.com/argoproj/argo-rollouts/issues/2913) ([#2914](https://github.com/argoproj/argo-rollouts/issues/2914))
* Add prometheus timeout ([#2893](https://github.com/argoproj/argo-rollouts/issues/2893))
* Support Multiple ALB Ingresses ([#2639](https://github.com/argoproj/argo-rollouts/issues/2639))
* add merge key to analysis template ([#2842](https://github.com/argoproj/argo-rollouts/issues/2842))
* retain TLS configuration for canary ingresses in the nginx integration. Fixes [#1134](https://github.com/argoproj/argo-rollouts/issues/1134) ([#2679](https://github.com/argoproj/argo-rollouts/issues/2679))
* **analysis:** Adds rollout Spec.Selector.MatchLabels to AnalysisRun. Fixes [#2888](https://github.com/argoproj/argo-rollouts/issues/2888) ([#2903](https://github.com/argoproj/argo-rollouts/issues/2903))
* **controller:** Add custom metadata support for AnalysisRun. Fixes [#2740](https://github.com/argoproj/argo-rollouts/issues/2740) ([#2743](https://github.com/argoproj/argo-rollouts/issues/2743))
* **dashboard:** Refresh Rollouts dashboard UI ([#2723](https://github.com/argoproj/argo-rollouts/issues/2723))
* **metricprovider:** allow user to define metrics.provider.job.metadata ([#2762](https://github.com/argoproj/argo-rollouts/issues/2762))

### Fix

* make new alb fullName field  optional for backward compatability ([#2806](https://github.com/argoproj/argo-rollouts/issues/2806))
* cloudwatch metrics provider multiple dimensions ([#2932](https://github.com/argoproj/argo-rollouts/issues/2932))
*  rollout not modify the VirtualService whit setHeaderRoute step with workloadRef ([#2797](https://github.com/argoproj/argo-rollouts/issues/2797))
* get new httpRoutesI after removeRoute() to avoid duplicates. Fixes [#2769](https://github.com/argoproj/argo-rollouts/issues/2769) ([#2887](https://github.com/argoproj/argo-rollouts/issues/2887))
* change logic of analysis run to better handle errors ([#2695](https://github.com/argoproj/argo-rollouts/issues/2695))
* istio dropping fields during removing of managed routes ([#2692](https://github.com/argoproj/argo-rollouts/issues/2692))
* resolve args to metric in garbage collection function ([#2843](https://github.com/argoproj/argo-rollouts/issues/2843))
* properly wrap Datadog API v2 request body ([#2771](https://github.com/argoproj/argo-rollouts/issues/2771)) ([#2775](https://github.com/argoproj/argo-rollouts/issues/2775))
* add required ingress permission ([#2933](https://github.com/argoproj/argo-rollouts/issues/2933))
* **analysis:** Adding field in YAML to provide region for Sigv4 signing.  ([#2794](https://github.com/argoproj/argo-rollouts/issues/2794))
* **analysis:** Graphite query - remove whitespaces ([#2752](https://github.com/argoproj/argo-rollouts/issues/2752))
* **analysis:** Graphite metric provider - index out of range [0] with length 0 ([#2751](https://github.com/argoproj/argo-rollouts/issues/2751))
* **controller:** Remove name label from some k8s client metrics on events and replicasets ([#2851](https://github.com/argoproj/argo-rollouts/issues/2851))
* **controller:** Fix for rollouts getting stuck in loop ([#2689](https://github.com/argoproj/argo-rollouts/issues/2689))
* **controller:** Add klog logrus bridge. Fixes [#2707](https://github.com/argoproj/argo-rollouts/issues/2707). ([#2701](https://github.com/argoproj/argo-rollouts/issues/2701))
* **trafficrouting:** apply stable selectors on canary service on rollout abort [#2781](https://github.com/argoproj/argo-rollouts/issues/2781) ([#2818](https://github.com/argoproj/argo-rollouts/issues/2818))

### Refactor

* change plugin naming pattern [#2720](https://github.com/argoproj/argo-rollouts/issues/2720) ([#2722](https://github.com/argoproj/argo-rollouts/issues/2722))

### BREAKING CHANGE


The metric labels have changed on controller_clientset_k8s_request_total to not include the name of the resource for events and replicasets. These names have generated hashes in them and cause really high cardinality.

Remove name label from k8s some client metrics

The `name` label in the `controller_clientset_k8s_request_total` metric
produce an excessive amount of cardinality for `events` and `replicasets`.
This can lead to hundreds of thousands of unique metrics over a couple
weeks in a large deployment. Set the name to "N/A" for these client request
types.


<a name="v1.5.1"></a>
## [v1.5.1](https://github.com/argoproj/argo-rollouts/compare/v1.5.0...v1.5.1) (2023-05-24)

### Ci

* use keyless signing for main and release branches ([#2783](https://github.com/argoproj/argo-rollouts/issues/2783))

### Fix

* make new alb fullName field  optional for backward compatability ([#2806](https://github.com/argoproj/argo-rollouts/issues/2806))
* properly wrap Datadog API v2 request body ([#2771](https://github.com/argoproj/argo-rollouts/issues/2771)) ([#2775](https://github.com/argoproj/argo-rollouts/issues/2775))


<a name="v1.5.0"></a>
## [v1.5.0](https://github.com/argoproj/argo-rollouts/compare/v1.5.0-rc1...v1.5.0) (2023-05-05)

### Chore

* bump k8s deps to v0.25.8 ([#2712](https://github.com/argoproj/argo-rollouts/issues/2712))

### Docs

* fix link to plugins for traffic routers ([#2719](https://github.com/argoproj/argo-rollouts/issues/2719))
* copy argo cd docs drop down fix ([#2731](https://github.com/argoproj/argo-rollouts/issues/2731))

### Fix

* istio dropping fields during removing of managed routes ([#2692](https://github.com/argoproj/argo-rollouts/issues/2692))
* change logic of analysis run to better handle errors ([#2695](https://github.com/argoproj/argo-rollouts/issues/2695))
* **controller:** Fix for rollouts getting stuck in loop ([#2689](https://github.com/argoproj/argo-rollouts/issues/2689))
* **controller:** Add klog logrus bridge. Fixes [#2707](https://github.com/argoproj/argo-rollouts/issues/2707). ([#2701](https://github.com/argoproj/argo-rollouts/issues/2701))


<a name="v1.5.0-rc1"></a>
## [v1.5.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.4.1...v1.5.0-rc1) (2023-03-27)

### Build

* manually run auto changelog and fix workflow ([#2494](https://github.com/argoproj/argo-rollouts/issues/2494))

### Chore

* update e2e k8s versions ([#2637](https://github.com/argoproj/argo-rollouts/issues/2637))
* Remove namespaced crds ([#2516](https://github.com/argoproj/argo-rollouts/issues/2516))
* fix dependabot broken dependency ([#2529](https://github.com/argoproj/argo-rollouts/issues/2529))
* disable docker sbom and attestations ([#2528](https://github.com/argoproj/argo-rollouts/issues/2528))
* improve e2e test timing ([#2577](https://github.com/argoproj/argo-rollouts/issues/2577))
* fix typo for json tag on rollbackWindow ([#2598](https://github.com/argoproj/argo-rollouts/issues/2598))
* update package dependencie ([#2602](https://github.com/argoproj/argo-rollouts/issues/2602))
* bump node version and set openssl-legacy-provider ([#2606](https://github.com/argoproj/argo-rollouts/issues/2606))
* switch to distroless for cli/dashboard image ([#2596](https://github.com/argoproj/argo-rollouts/issues/2596))
* add Tuhu to users ([#2630](https://github.com/argoproj/argo-rollouts/issues/2630))
* bump deps for prisma ([#2643](https://github.com/argoproj/argo-rollouts/issues/2643))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.6 to 1.25.7 ([#2682](https://github.com/argoproj/argo-rollouts/issues/2682))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.15 to 1.18.16 ([#2652](https://github.com/argoproj/argo-rollouts/issues/2652))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.16 to 1.18.17 ([#2659](https://github.com/argoproj/argo-rollouts/issues/2659))
* **deps:** bump github.com/antonmedv/expr from 1.12.2 to 1.12.3 ([#2653](https://github.com/argoproj/argo-rollouts/issues/2653))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.5 to 1.19.6 ([#2654](https://github.com/argoproj/argo-rollouts/issues/2654))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.4 to 1.25.5 ([#2655](https://github.com/argoproj/argo-rollouts/issues/2655))
* **deps:** bump github.com/antonmedv/expr from 1.12.1 to 1.12.2 ([#2649](https://github.com/argoproj/argo-rollouts/issues/2649))
* **deps:** bump google.golang.org/protobuf from 1.28.1 to 1.29.0 ([#2646](https://github.com/argoproj/argo-rollouts/issues/2646))
* **deps:** bump github.com/golang/protobuf from 1.5.2 to 1.5.3 ([#2645](https://github.com/argoproj/argo-rollouts/issues/2645))
* **deps:** bump github.com/prometheus/common from 0.41.0 to 0.42.0 ([#2644](https://github.com/argoproj/argo-rollouts/issues/2644))
* **deps:** bump minimist from 1.2.5 to 1.2.8 in /ui ([#2638](https://github.com/argoproj/argo-rollouts/issues/2638))
* **deps:** bump github.com/hashicorp/go-plugin from 1.4.8 to 1.4.9 ([#2636](https://github.com/argoproj/argo-rollouts/issues/2636))
* **deps:** bump github.com/prometheus/common from 0.40.0 to 0.41.0 ([#2634](https://github.com/argoproj/argo-rollouts/issues/2634))
* **deps:** bump google.golang.org/protobuf from 1.29.0 to 1.29.1 ([#2660](https://github.com/argoproj/argo-rollouts/issues/2660))
* **deps:** bump google.golang.org/protobuf from 1.29.1 to 1.30.0 ([#2665](https://github.com/argoproj/argo-rollouts/issues/2665))
* **deps:** bump github.com/stretchr/testify from 1.8.1 to 1.8.2 ([#2627](https://github.com/argoproj/argo-rollouts/issues/2627))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.6 to 1.19.7 ([#2672](https://github.com/argoproj/argo-rollouts/issues/2672))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.3 to 1.25.4 ([#2617](https://github.com/argoproj/argo-rollouts/issues/2617))
* **deps:** bump github.com/antonmedv/expr from 1.12.0 to 1.12.1 ([#2619](https://github.com/argoproj/argo-rollouts/issues/2619))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.4 to 1.19.5 ([#2616](https://github.com/argoproj/argo-rollouts/issues/2616))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 from 1.19.3 to 1.19.4 ([#2612](https://github.com/argoproj/argo-rollouts/issues/2612))
* **deps:** bump github.com/prometheus/common from 0.39.0 to 0.40.0 ([#2611](https://github.com/argoproj/argo-rollouts/issues/2611))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.13 to 1.18.14 ([#2614](https://github.com/argoproj/argo-rollouts/issues/2614))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.2 to 1.25.3 ([#2615](https://github.com/argoproj/argo-rollouts/issues/2615))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.14 to 1.18.15 ([#2618](https://github.com/argoproj/argo-rollouts/issues/2618))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config from 1.18.17 to 1.18.19 ([#2673](https://github.com/argoproj/argo-rollouts/issues/2673))
* **deps:** bump imjasonh/setup-crane from 0.2 to 0.3 ([#2600](https://github.com/argoproj/argo-rollouts/issues/2600))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch from 1.25.5 to 1.25.6 ([#2671](https://github.com/argoproj/argo-rollouts/issues/2671))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2593](https://github.com/argoproj/argo-rollouts/issues/2593))
* **deps:** bump github.com/antonmedv/expr from 1.12.3 to 1.12.5 ([#2670](https://github.com/argoproj/argo-rollouts/issues/2670))
* **deps:** bump google.golang.org/grpc from 1.52.3 to 1.53.0 ([#2574](https://github.com/argoproj/argo-rollouts/issues/2574))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2565](https://github.com/argoproj/argo-rollouts/issues/2565))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2564](https://github.com/argoproj/argo-rollouts/issues/2564))
* **deps:** bump github.com/antonmedv/expr from 1.11.0 to 1.12.0 ([#2567](https://github.com/argoproj/argo-rollouts/issues/2567))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.17.3 to 1.17.4 ([#2566](https://github.com/argoproj/argo-rollouts/issues/2566))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2563](https://github.com/argoproj/argo-rollouts/issues/2563))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2559](https://github.com/argoproj/argo-rollouts/issues/2559))
* **deps:** bump github.com/antonmedv/expr from 1.9.0 to 1.11.0 ([#2558](https://github.com/argoproj/argo-rollouts/issues/2558))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2555](https://github.com/argoproj/argo-rollouts/issues/2555))
* **deps:** bump docker/build-push-action from 3.3.0 to 4.0.0 ([#2550](https://github.com/argoproj/argo-rollouts/issues/2550))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 ([#2544](https://github.com/argoproj/argo-rollouts/issues/2544))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2542](https://github.com/argoproj/argo-rollouts/issues/2542))
* **deps:** bump google.golang.org/grpc from 1.52.1 to 1.52.3 ([#2541](https://github.com/argoproj/argo-rollouts/issues/2541))
* **deps:** bump google.golang.org/grpc from 1.52.0 to 1.52.1 ([#2538](https://github.com/argoproj/argo-rollouts/issues/2538))
* **deps:** bump dependabot/fetch-metadata from 1.3.5 to 1.3.6 ([#2537](https://github.com/argoproj/argo-rollouts/issues/2537))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2534](https://github.com/argoproj/argo-rollouts/issues/2534))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2533](https://github.com/argoproj/argo-rollouts/issues/2533))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2532](https://github.com/argoproj/argo-rollouts/issues/2532))
* **deps:** bump google.golang.org/grpc from 1.53.0 to 1.54.0 ([#2674](https://github.com/argoproj/argo-rollouts/issues/2674))
* **deps:** bump actions/setup-go from 3 to 4 ([#2663](https://github.com/argoproj/argo-rollouts/issues/2663))
* **deps:** bump github.com/antonmedv/expr from 1.9.0 to 1.10.0 ([#2527](https://github.com/argoproj/argo-rollouts/issues/2527))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2523](https://github.com/argoproj/argo-rollouts/issues/2523))
* **deps:** bump actions/stale from 7 to 8 ([#2677](https://github.com/argoproj/argo-rollouts/issues/2677))
* **deps:** bump google.golang.org/grpc from 1.51.0 to 1.52.0 ([#2513](https://github.com/argoproj/argo-rollouts/issues/2513))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2505](https://github.com/argoproj/argo-rollouts/issues/2505))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2506](https://github.com/argoproj/argo-rollouts/issues/2506))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2504](https://github.com/argoproj/argo-rollouts/issues/2504))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2497](https://github.com/argoproj/argo-rollouts/issues/2497))
* **deps:** bump actions/stale from 6 to 7 ([#2496](https://github.com/argoproj/argo-rollouts/issues/2496))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2492](https://github.com/argoproj/argo-rollouts/issues/2492))

### Docs

* Mention Internet Bug Bounty in the security policy ([#2642](https://github.com/argoproj/argo-rollouts/issues/2642))
* Update Changelog ([#2625](https://github.com/argoproj/argo-rollouts/issues/2625))
* fix missing links for getting started documentation ([#2557](https://github.com/argoproj/argo-rollouts/issues/2557))
* fix spelling in example notification templates ([#2554](https://github.com/argoproj/argo-rollouts/issues/2554))
* Add best practice for reducing memory usage ([#2545](https://github.com/argoproj/argo-rollouts/issues/2545))
* commit generated docs for readthedocs.org ([#2535](https://github.com/argoproj/argo-rollouts/issues/2535))
* fix incorrect description for autoPromotionSeconds ([#2525](https://github.com/argoproj/argo-rollouts/issues/2525))
* manually add changelog due to action failure ([#2510](https://github.com/argoproj/argo-rollouts/issues/2510))
* fix typo apisix ([#2508](https://github.com/argoproj/argo-rollouts/issues/2508))
* add release schedule ([#2446](https://github.com/argoproj/argo-rollouts/issues/2446))
* fix rendering by upgrading deps ([#2495](https://github.com/argoproj/argo-rollouts/issues/2495))

### Feat

* Apache APISIX SetHeader support. Fixes [#2668](https://github.com/argoproj/argo-rollouts/issues/2668) ([#2678](https://github.com/argoproj/argo-rollouts/issues/2678))
* support N nginx ingresses ([#2467](https://github.com/argoproj/argo-rollouts/issues/2467))
* Add Service field to Rollout Experiment to allow service creation ([#2633](https://github.com/argoproj/argo-rollouts/issues/2633))
* Provide time.Parse and time.Now while evaluating notification trigger condition ([#2206](https://github.com/argoproj/argo-rollouts/issues/2206))
* Allow switching between Datadog v1 and v2. Fixes [#2549](https://github.com/argoproj/argo-rollouts/issues/2549) ([#2592](https://github.com/argoproj/argo-rollouts/issues/2592))
* add support for traffic router plugins ([#2573](https://github.com/argoproj/argo-rollouts/issues/2573))
* Add name attribute to ServicePort ([#2572](https://github.com/argoproj/argo-rollouts/issues/2572))
* metric plugin system based on hashicorp go-plugin ([#2514](https://github.com/argoproj/argo-rollouts/issues/2514))
* Adding SigV4 Option for Prometheus Metric Analysis ([#2489](https://github.com/argoproj/argo-rollouts/issues/2489))
* **analysis:** add Apache SkyWalking as metrics provider
* **controller:** Adding status.alb.canaryTargetGroup.fullName for ALB. Fixes [#2589](https://github.com/argoproj/argo-rollouts/issues/2589) ([#2604](https://github.com/argoproj/argo-rollouts/issues/2604))

### Fix

* update GetTargetGroupMetadata to call DescribeTags in batches ([#2570](https://github.com/argoproj/argo-rollouts/issues/2570))
* switch service selector back to stable on canary service when aborted ([#2540](https://github.com/argoproj/argo-rollouts/issues/2540))
* change log generator to only add CHANGELOG.md ([#2626](https://github.com/argoproj/argo-rollouts/issues/2626))
* Rollback change on service creation with weightless experiments ([#2624](https://github.com/argoproj/argo-rollouts/issues/2624))
* flakey TestWriteBackToInformer test ([#2621](https://github.com/argoproj/argo-rollouts/issues/2621))
* remove outdated ioutil package dependencies ([#2583](https://github.com/argoproj/argo-rollouts/issues/2583))
* analysis information box [#2530](https://github.com/argoproj/argo-rollouts/issues/2530)  ([#2575](https://github.com/argoproj/argo-rollouts/issues/2575))
* support only tls in virtual services ([#2502](https://github.com/argoproj/argo-rollouts/issues/2502))
* **analysis:** Nil Pointer Fixes [#2458](https://github.com/argoproj/argo-rollouts/issues/2458) ([#2680](https://github.com/argoproj/argo-rollouts/issues/2680))

### BREAKING CHANGE


There was an unintentional change in behavior related to service creation with experiments introduced in v1.4.0 this has been reverted in v1.4.1 back to the original behavior. In v1.4.0 services where always created with for inline experiments even if there was no weight set. In 1.4.1 we go back to the original behavior of requiring weight to be set in order to create a service.


<a name="v1.4.1"></a>
## [v1.4.1](https://github.com/argoproj/argo-rollouts/compare/v1.4.0...v1.4.1) (2023-02-20)

### Build

* manually run auto changelog and fix workflow ([#2494](https://github.com/argoproj/argo-rollouts/issues/2494))

### Chore

* bump node version and set openssl-legacy-provider ([#2606](https://github.com/argoproj/argo-rollouts/issues/2606))
* fix typo for json tag on rollbackWindow ([#2598](https://github.com/argoproj/argo-rollouts/issues/2598))
* disable docker sbom and attestations ([#2528](https://github.com/argoproj/argo-rollouts/issues/2528))

### Docs

* commit generated docs for readthedocs.org ([#2535](https://github.com/argoproj/argo-rollouts/issues/2535))

### Feat

* Add name attribute to ServicePort ([#2572](https://github.com/argoproj/argo-rollouts/issues/2572))

### Fix

* update GetTargetGroupMetadata to call DescribeTags in batches ([#2570](https://github.com/argoproj/argo-rollouts/issues/2570))
* Rollback change on service creation with weightless experiments ([#2624](https://github.com/argoproj/argo-rollouts/issues/2624))

### BREAKING CHANGE


There was an unintentional change in behavior related to service creation with experiments introduced in v1.4.0 this has been reverted in v1.4.1 back to the original behavior. In v1.4.0 services where always created with for inline experiments even if there was no weight set. In 1.4.1 we go back to the original behavior of requiring weight to be set in order to create a service.


<a name="v1.4.0"></a>
## [v1.4.0](https://github.com/argoproj/argo-rollouts/compare/v1.4.0-rc1...v1.4.0) (2023-01-03)

### Docs

* fix rendering by upgrading deps ([#2495](https://github.com/argoproj/argo-rollouts/issues/2495))

### Fix

* support only tls in virtual services ([#2502](https://github.com/argoproj/argo-rollouts/issues/2502))


<a name="v1.4.0-rc1"></a>
## [v1.4.0-rc1](https://github.com/argoproj/argo-rollouts/compare/v1.3.3...v1.4.0-rc1) (2022-12-20)

### Build

* use fixed docker repository because we can't reach accross jobs ([#2474](https://github.com/argoproj/argo-rollouts/issues/2474))
* copy proto files from GOPATH so we can clone outside of GOPATH ([#2360](https://github.com/argoproj/argo-rollouts/issues/2360))
* add sha256 checksums for all released bins ([#2332](https://github.com/argoproj/argo-rollouts/issues/2332))

### Chore

* Add Yotpo to USERS.md
* upgrade golang to 1.19 ([#2219](https://github.com/argoproj/argo-rollouts/issues/2219))
* remove deprecated -i for go build ([#2047](https://github.com/argoproj/argo-rollouts/issues/2047))
* rename the examples/trafffic-management directory to istio ([#2315](https://github.com/argoproj/argo-rollouts/issues/2315))
* update stable tag conditionally ([#2480](https://github.com/argoproj/argo-rollouts/issues/2480))
* fix checksum generation ([#2481](https://github.com/argoproj/argo-rollouts/issues/2481))
* add optum to users list ([#2466](https://github.com/argoproj/argo-rollouts/issues/2466))
* use docker login to sign images ([#2479](https://github.com/argoproj/argo-rollouts/issues/2479))
* use correct image for plugin container ([#2478](https://github.com/argoproj/argo-rollouts/issues/2478))
* Add example for istio-subset-split ([#2318](https://github.com/argoproj/argo-rollouts/issues/2318))
* add deprecation notice for rollout_phase in docs ([#2377](https://github.com/argoproj/argo-rollouts/issues/2377)) ([#2378](https://github.com/argoproj/argo-rollouts/issues/2378))
* sign container images and checksum assets ([#2334](https://github.com/argoproj/argo-rollouts/issues/2334))
* **cli:** add darwin arm64 to build and release ([#2264](https://github.com/argoproj/argo-rollouts/issues/2264))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2487](https://github.com/argoproj/argo-rollouts/issues/2487))
* **deps:** bump github.com/prometheus/common from 0.37.0 to 0.38.0 ([#2468](https://github.com/argoproj/argo-rollouts/issues/2468))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2455](https://github.com/argoproj/argo-rollouts/issues/2455))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2454](https://github.com/argoproj/argo-rollouts/issues/2454))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2452](https://github.com/argoproj/argo-rollouts/issues/2452))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 ([#2447](https://github.com/argoproj/argo-rollouts/issues/2447))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2439](https://github.com/argoproj/argo-rollouts/issues/2439))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2430](https://github.com/argoproj/argo-rollouts/issues/2430))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2429](https://github.com/argoproj/argo-rollouts/issues/2429))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2428](https://github.com/argoproj/argo-rollouts/issues/2428))
* **deps:** bump google.golang.org/grpc from 1.50.1 to 1.51.0 ([#2421](https://github.com/argoproj/argo-rollouts/issues/2421))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2418](https://github.com/argoproj/argo-rollouts/issues/2418))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2417](https://github.com/argoproj/argo-rollouts/issues/2417))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2414](https://github.com/argoproj/argo-rollouts/issues/2414))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2413](https://github.com/argoproj/argo-rollouts/issues/2413))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2412](https://github.com/argoproj/argo-rollouts/issues/2412))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2409](https://github.com/argoproj/argo-rollouts/issues/2409))
* **deps:** bump github.com/prometheus/client_golang ([#2469](https://github.com/argoproj/argo-rollouts/issues/2469))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2404](https://github.com/argoproj/argo-rollouts/issues/2404))
* **deps:** bump notification engine ([#2470](https://github.com/argoproj/argo-rollouts/issues/2470))
* **deps:** bump codecov/codecov-action from 2.1.0 to 3.1.1 ([#2251](https://github.com/argoproj/argo-rollouts/issues/2251))
* **deps:** bump github.com/prometheus/common from 0.38.0 to 0.39.0 ([#2476](https://github.com/argoproj/argo-rollouts/issues/2476))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2477](https://github.com/argoproj/argo-rollouts/issues/2477))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.17.2 to 1.17.3 ([#2484](https://github.com/argoproj/argo-rollouts/issues/2484))
* **deps:** bump dependabot/fetch-metadata from 1.3.4 to 1.3.5 ([#2390](https://github.com/argoproj/argo-rollouts/issues/2390))
* **deps:** bump imjasonh/setup-crane from 0.1 to 0.2 ([#2387](https://github.com/argoproj/argo-rollouts/issues/2387))
* **deps:** upgrade ui deps to fix high security cve's ([#2345](https://github.com/argoproj/argo-rollouts/issues/2345))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2406](https://github.com/argoproj/argo-rollouts/issues/2406))
* **deps:** bump actions/upload-artifact from 2 to 3 ([#1973](https://github.com/argoproj/argo-rollouts/issues/1973))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 ([#2381](https://github.com/argoproj/argo-rollouts/issues/2381))
* **deps:** bump github.com/spf13/cobra from 1.6.0 to 1.6.1 ([#2370](https://github.com/argoproj/argo-rollouts/issues/2370))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2366](https://github.com/argoproj/argo-rollouts/issues/2366))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2367](https://github.com/argoproj/argo-rollouts/issues/2367))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.17.0 to 1.17.1 ([#2369](https://github.com/argoproj/argo-rollouts/issues/2369))
* **deps:** bump github.com/stretchr/testify from 1.8.0 to 1.8.1 ([#2368](https://github.com/argoproj/argo-rollouts/issues/2368))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2365](https://github.com/argoproj/argo-rollouts/issues/2365))
* **deps:** bump github.com/aws/aws-sdk-go-v2 from 1.16.16 to 1.17.0 ([#2364](https://github.com/argoproj/argo-rollouts/issues/2364))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2361](https://github.com/argoproj/argo-rollouts/issues/2361))
* **deps:** bump github.com/prometheus/client_model from 0.2.0 to 0.3.0 ([#2349](https://github.com/argoproj/argo-rollouts/issues/2349))
* **deps:** bump github.com/valyala/fasttemplate from 1.2.1 to 1.2.2 ([#2348](https://github.com/argoproj/argo-rollouts/issues/2348))
* **deps:** bump github.com/newrelic/newrelic-client-go ([#2344](https://github.com/argoproj/argo-rollouts/issues/2344))
* **deps:** bump google.golang.org/grpc from 1.50.0 to 1.50.1 ([#2340](https://github.com/argoproj/argo-rollouts/issues/2340))
* **deps:** bump github.com/prometheus/common from 0.36.0 to 0.37.0 ([#2143](https://github.com/argoproj/argo-rollouts/issues/2143))
* **deps:** bump github.com/sirupsen/logrus from 1.8.1 to 1.9.0 ([#2152](https://github.com/argoproj/argo-rollouts/issues/2152))
* **deps:** bump github.com/spf13/cobra from 1.5.0 to 1.6.0 ([#2313](https://github.com/argoproj/argo-rollouts/issues/2313))
* **deps:** bump github.com/newrelic/newrelic-client-go ([#2267](https://github.com/argoproj/argo-rollouts/issues/2267))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2307](https://github.com/argoproj/argo-rollouts/issues/2307))
* **deps:** bump docker/build-push-action from 2 to 3 ([#2306](https://github.com/argoproj/argo-rollouts/issues/2306))
* **deps:** bump docker/setup-buildx-action from 1 to 2 ([#2305](https://github.com/argoproj/argo-rollouts/issues/2305))
* **deps:** bump github.com/influxdata/influxdb-client-go/v2 ([#2304](https://github.com/argoproj/argo-rollouts/issues/2304))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2295](https://github.com/argoproj/argo-rollouts/issues/2295))
* **deps:** bump google.golang.org/protobuf from 1.28.0 to 1.28.1 ([#2296](https://github.com/argoproj/argo-rollouts/issues/2296))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/cloudwatch ([#2255](https://github.com/argoproj/argo-rollouts/issues/2255))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2294](https://github.com/argoproj/argo-rollouts/issues/2294))
* **deps:** bump google.golang.org/grpc from 1.47.0 to 1.50.0 ([#2293](https://github.com/argoproj/argo-rollouts/issues/2293))
* **deps:** bump docker/metadata-action from 3 to 4 ([#2292](https://github.com/argoproj/argo-rollouts/issues/2292))
* **deps:** bump github.com/aws/aws-sdk-go-v2/service/elasticloadbalancingv2 ([#2486](https://github.com/argoproj/argo-rollouts/issues/2486))
* **deps:** bump docker/login-action from 1 to 2 ([#2288](https://github.com/argoproj/argo-rollouts/issues/2288))
* **deps:** bump actions/setup-go from 2 to 3 ([#2287](https://github.com/argoproj/argo-rollouts/issues/2287))
* **deps:** bump dependabot/fetch-metadata from 1.3.3 to 1.3.4 ([#2286](https://github.com/argoproj/argo-rollouts/issues/2286))
* **deps:** bump EnricoMi/publish-unit-test-result-action from 1 to 2 ([#2285](https://github.com/argoproj/argo-rollouts/issues/2285))
* **deps:** bump actions/setup-python from 2 to 4.1.0 ([#2134](https://github.com/argoproj/argo-rollouts/issues/2134))
* **deps:** bump actions/cache from 2 to 3.0.1 ([#1940](https://github.com/argoproj/argo-rollouts/issues/1940))
* **deps:** bump docker/setup-qemu-action from 1 to 2 ([#2284](https://github.com/argoproj/argo-rollouts/issues/2284))
* **deps:** bump actions/checkout from 2 to 3.1.0 ([#2283](https://github.com/argoproj/argo-rollouts/issues/2283))
* **deps:** bump github.com/aws/aws-sdk-go-v2/config ([#2485](https://github.com/argoproj/argo-rollouts/issues/2485))
* **deps:** bump github/codeql-action from 1 to 2 ([#2289](https://github.com/argoproj/argo-rollouts/issues/2289))

### Ci

* create stable tag for docs ([#2402](https://github.com/argoproj/argo-rollouts/issues/2402))
* fix some github actions warnings ([#2375](https://github.com/argoproj/argo-rollouts/issues/2375))
* add link to conventional pr check in pr template ([#2346](https://github.com/argoproj/argo-rollouts/issues/2346))
* auto generate changelog ([#2321](https://github.com/argoproj/argo-rollouts/issues/2321))
* adjust settings for stale pr and issues ([#2341](https://github.com/argoproj/argo-rollouts/issues/2341))
* fix pr lint check ([#2336](https://github.com/argoproj/argo-rollouts/issues/2336))
* add auto close to issues and prs ([#2319](https://github.com/argoproj/argo-rollouts/issues/2319))
* Add github action for PR Conventional Commits ([#2320](https://github.com/argoproj/argo-rollouts/issues/2320))

### Cleanup

* rename temlateref to templateref ([#2154](https://github.com/argoproj/argo-rollouts/issues/2154))

### Docs

* Add traffic router support to readme ([#2444](https://github.com/argoproj/argo-rollouts/issues/2444))
* fix typo in helm Argo rollouts ([#2442](https://github.com/argoproj/argo-rollouts/issues/2442))
* correct syntax of canary setMirrorRoute's value ([#2431](https://github.com/argoproj/argo-rollouts/issues/2431))
* Explain upgrade process ([#2424](https://github.com/argoproj/argo-rollouts/issues/2424))
* add progressive delivery with gitops example for openshift ([#2400](https://github.com/argoproj/argo-rollouts/issues/2400))
* fix !important block typo ([#2372](https://github.com/argoproj/argo-rollouts/issues/2372))
* mention supported versions ([#2163](https://github.com/argoproj/argo-rollouts/issues/2163))
* Added blog post for minimize impact in Kubernetes using Progressive Delivery and customer side impact ([#2355](https://github.com/argoproj/argo-rollouts/issues/2355))
* Update docs for new openapi kustomize support ([#2216](https://github.com/argoproj/argo-rollouts/issues/2216))
* add artifact badge ([#2331](https://github.com/argoproj/argo-rollouts/issues/2331))
* Use new Google Analytics 4 site tag ([#2299](https://github.com/argoproj/argo-rollouts/issues/2299))
* Fixed read the docs rendering ([#2277](https://github.com/argoproj/argo-rollouts/issues/2277))
* common questions for Rollbacks ([#2027](https://github.com/argoproj/argo-rollouts/issues/2027))
* add OpsVerse as an official user (USERS.md) ([#2209](https://github.com/argoproj/argo-rollouts/issues/2209))
* Fix the controller annotation to enable data scrapping ([#2238](https://github.com/argoproj/argo-rollouts/issues/2238))
* Update release docs for versioned formula ([#2245](https://github.com/argoproj/argo-rollouts/issues/2245))
* add Opensurvey to USERS.md ([#2195](https://github.com/argoproj/argo-rollouts/issues/2195))
* **trafficrouting:** fix docs warning to github style markdown ([#2342](https://github.com/argoproj/argo-rollouts/issues/2342))

### Feat

* Implement Issue [#1779](https://github.com/argoproj/argo-rollouts/issues/1779): add rollout.Spec.Strategy.Canary.MinPodsPerReplicaSet ([#2448](https://github.com/argoproj/argo-rollouts/issues/2448))
* Apache APISIX support. Fixes [#2395](https://github.com/argoproj/argo-rollouts/issues/2395) ([#2437](https://github.com/argoproj/argo-rollouts/issues/2437))
* rollback windows. Fixes [#574](https://github.com/argoproj/argo-rollouts/issues/574) ([#2394](https://github.com/argoproj/argo-rollouts/issues/2394))
* Support TCP routes traffic splitting for Istio VirtualService ([#1659](https://github.com/argoproj/argo-rollouts/issues/1659))
* add support for getting the replicaset name via templating ([#2396](https://github.com/argoproj/argo-rollouts/issues/2396))
* Allow Traffic shaping through header based routing for ALB ([#2214](https://github.com/argoproj/argo-rollouts/issues/2214))
* Add support for spec.ingressClassName ([#2178](https://github.com/argoproj/argo-rollouts/issues/2178))
* **cli:** dynamic shell completion for main resources names (rollouts, experiments, analysisrun) ([#2379](https://github.com/argoproj/argo-rollouts/issues/2379))
* **cli:** add port flag for dashboard command ([#2383](https://github.com/argoproj/argo-rollouts/issues/2383))
* **controller:** don't hardcode experiment ports; always create service ([#2397](https://github.com/argoproj/argo-rollouts/issues/2397))

### Fix

* set gopath in makefile ([#2398](https://github.com/argoproj/argo-rollouts/issues/2398))
* dev build can set DEV_IMAGE=true ([#2440](https://github.com/argoproj/argo-rollouts/issues/2440))
* add patch verb to deployment resource ([#2407](https://github.com/argoproj/argo-rollouts/issues/2407))
* rootPath support so that it uses the embedded files system ([#2198](https://github.com/argoproj/argo-rollouts/issues/2198))
* change completed condition so it only triggers on pod hash changes also adds an event for when it  does changes. ([#2203](https://github.com/argoproj/argo-rollouts/issues/2203))
* enable notifications without when condition ([#2231](https://github.com/argoproj/argo-rollouts/issues/2231))
* UI not redirecting on / ([#2252](https://github.com/argoproj/argo-rollouts/issues/2252))
* nil pointer while linting with basic canary and ingresses ([#2256](https://github.com/argoproj/argo-rollouts/issues/2256))
* **analysis:** Fix Analysis Terminal Decision For Dry-Run Metrics ([#2399](https://github.com/argoproj/argo-rollouts/issues/2399))
* **analysis:** Make AR End When Only Dry-Run Metrics Are Defined ([#2230](https://github.com/argoproj/argo-rollouts/issues/2230))
* **analysis:** Avoid Infinite Error Message Append For Failed Dry-Run Metrics ([#2182](https://github.com/argoproj/argo-rollouts/issues/2182))
* **cli:** nil pointer while linting  ([#2324](https://github.com/argoproj/argo-rollouts/issues/2324))
* **controller:** leader election preventing two controllers running and gracefully shutting down ([#2291](https://github.com/argoproj/argo-rollouts/issues/2291))
* **controller:**  Fix k8s clientset controller metrics. Fixes [#2139](https://github.com/argoproj/argo-rollouts/issues/2139) ([#2261](https://github.com/argoproj/argo-rollouts/issues/2261))
* **dashboard:** correct mime type is returned. Fixes: [#2290](https://github.com/argoproj/argo-rollouts/issues/2290) ([#2303](https://github.com/argoproj/argo-rollouts/issues/2303))
* **example:** correct docs when metrics got result empty ([#2309](https://github.com/argoproj/argo-rollouts/issues/2309))
* **metricprovider:** Support jsonBody for web metric provider Fixes [#2275](https://github.com/argoproj/argo-rollouts/issues/2275) ([#2312](https://github.com/argoproj/argo-rollouts/issues/2312))
* **trafficrouting:** Do not block the switch of service selectors for single pod failures ([#2441](https://github.com/argoproj/argo-rollouts/issues/2441))

### Fixes

* **controller:** istio dropping fields not defined in type ([#2268](https://github.com/argoproj/argo-rollouts/issues/2268))

### Test

* **controller:** add extra checks to TestWriteBackToInformer ([#2326](https://github.com/argoproj/argo-rollouts/issues/2326))


<a name="v1.3.3"></a>
## [v1.3.3](https://github.com/argoproj/argo-rollouts/compare/v1.3.2...v1.3.3) (2023-02-24)

### Chore

* make docs match branch now that we are supporting versions
* bump node version and set openssl-legacy-provider ([#2606](https://github.com/argoproj/argo-rollouts/issues/2606))
* disable docker sbom and attestations ([#2528](https://github.com/argoproj/argo-rollouts/issues/2528))

### Docs

* commit generated docs for readthedocs.org ([#2535](https://github.com/argoproj/argo-rollouts/issues/2535))
* fix rendering by upgrading deps ([#2495](https://github.com/argoproj/argo-rollouts/issues/2495))

### Fix

* support only tls in virtual services ([#2502](https://github.com/argoproj/argo-rollouts/issues/2502))


<a name="v1.3.2"></a>
## [v1.3.2](https://github.com/argoproj/argo-rollouts/compare/v1.3.1...v1.3.2) (2022-12-15)

### Chore

* fix checksum generation ([#2481](https://github.com/argoproj/argo-rollouts/issues/2481))

### Docs

* Fixed read the docs rendering ([#2277](https://github.com/argoproj/argo-rollouts/issues/2277))

### Fix

* **analysis:** Make AR End When Only Dry-Run Metrics Are Defined ([#2230](https://github.com/argoproj/argo-rollouts/issues/2230))
* **dashboard:** correct mime type is returned. Fixes: [#2290](https://github.com/argoproj/argo-rollouts/issues/2290) ([#2303](https://github.com/argoproj/argo-rollouts/issues/2303))
* **trafficrouting:** Do not block the switch of service selectors for single pod failures ([#2441](https://github.com/argoproj/argo-rollouts/issues/2441))


<a name="v1.3.1"></a>
## [v1.3.1](https://github.com/argoproj/argo-rollouts/compare/v1.3.0...v1.3.1) (2022-09-29)

### Fix

* nil pointer while linting with basic canary and ingresses ([#2256](https://github.com/argoproj/argo-rollouts/issues/2256))
* UI not redirecting on / ([#2252](https://github.com/argoproj/argo-rollouts/issues/2252))
* **controller:**  Fix k8s clientset controller metrics. Fixes [#2139](https://github.com/argoproj/argo-rollouts/issues/2139) ([#2261](https://github.com/argoproj/argo-rollouts/issues/2261))

### Fixes

* **controller:** istio dropping fields not defined in type ([#2268](https://github.com/argoproj/argo-rollouts/issues/2268))

