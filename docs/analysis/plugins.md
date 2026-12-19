# Metric Plugins

!!! warning "Beta Feature (Since 1.5.0)"

    This is a [beta-quality](https://github.com/argoproj/argoproj/blob/main/community/feature-status.md#beta)
    feature that allows you to support metric providers that are not natively supported.

Argo Rollouts supports getting analysis metrics via 3rd party [plugin system](../plugins.md). This allows users to extend the capabilities of Rollouts
to support metric providers that are not natively supported. Rollout's uses a plugin library called
[go-plugin](https://github.com/hashicorp/go-plugin) to do this. You can find a sample plugin
here: [rollouts-plugin-metric-sample-prometheus](https://github.com/argoproj-labs/rollouts-plugin-metric-sample-prometheus)

## Installing

There are two methods of installing and using an argo rollouts plugin. The first method is to mount up the plugin executable
into the rollouts controller container. The second method is to use an HTTP(S) server to host the plugin executable.

### Mounting the plugin executable into the rollouts controller container

There are a few ways to mount the plugin executable into the rollouts controller container. Some of these will depend on your
particular infrastructure. Here are a few methods:

- Using an init container to download the plugin executable
- Using a Kubernetes volume mount with a shared volume such as NFS, EBS, etc.
- Building the plugin into the rollouts controller container

Then you can use the configmap to point to the plugin executable file location. Example:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: argo-rollouts-config
data:
  metricProviderPlugins: |-
    - name: "argoproj-labs/sample-prometheus" # name of the plugin, it must match the name required by the plugin so it can find its configuration
      location: "file://./my-custom-plugin" # supports http(s):// urls and file://
```

### Using an HTTP(S) server to host the plugin executable

!!! warning "Installing a plugin with http(s)"

    Depending on which method you use to install and the plugin, there are some things to be aware of.
    The rollouts controller will not start if it can not download or find the plugin executable. This means that if you are using
    a method of installation that requires a download of the plugin and the server hosting the plugin for some reason is not available and the rollouts
    controllers pod got deleted while the server was down or is coming up for the first time, it will not be able to start until
    the server hosting the plugin is available again.

    Argo Rollouts will download the plugin at startup only once but if the pod is deleted it will need to download the plugin again on next startup. Running
    Argo Rollouts in HA mode can help a little with this situation because each pod will download the plugin at startup. So if a single pod gets
    deleted during a server outage, the other pods will still be able to take over because there will already be a plugin executable available to it. It is the
    responsibility of the Argo Rollouts administrator to define the plugin installation method considering the risks of each approach.

Argo Rollouts supports downloading the plugin executable from an HTTP(S) server. To use this method, you will need to
configure the controller via the `argo-rollouts-config` configmap and set `pluginLocation` to a http(s) url. Example:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: argo-rollouts-config
data:
  metricProviderPlugins: |-
    - name: "argoproj-labs/sample-prometheus" # name of the plugin, it must match the name required by the plugin so it can find its configuration
      location: "https://github.com/argoproj-labs/rollouts-plugin-metric-sample-prometheus/releases/download/v0.0.4/metric-plugin-linux-amd64" # supports http(s):// urls and file://
      sha256: "dac10cbf57633c9832a17f8c27d2ca34aa97dd3d" #optional sha256 checksum of the plugin executable
      headersFrom: #optional headers for the download via http request 
        - secretRef:
            name: secret-name
---
apiVersion: v1
kind: Secret
metadata:
  name: secret-name
stringData:
  Authorization: Basic <Base 64 TOKEN>
  My-Header: value
```



## Some words of caution

Depending on which method you use to install and the plugin, there are some things to be aware of.
The rollouts controller will not start if it can not download or find the plugin executable. This means that if you are using
a method of installation that requires a download of the plugin and the server hosting the plugin for some reason is not available and the rollouts
controllers pod got deleted while the server was down or is coming up for the first time, it will not be able to start until
the server hosting the plugin is available again.

Argo Rollouts will download the plugin at startup only once but if the pod is deleted it will need to download the plugin again on next startup. Running
Argo Rollouts in HA mode can help a little with this situation because each pod will download the plugin at startup. So if a single pod gets
deleted during a server outage, the other pods will still be able to take over because there will already be a plugin executable available to it. It is the
responsibility of the Argo Rollouts administrator to define the plugin installation method considering the risks of each approach.

## List of Available Plugins (alphabetical order)

If you have created a plugin, please submit a PR to add it to this list.

### [rollouts-plugin-metric-ai](https://github.com/argoproj-labs/rollouts-plugin-metric-ai)

- An AI-powered metric plugin that delegates analysis to an A2A (Agent-to-Agent) agent. The agent autonomously fetches stable/canary pod logs and returns structured analysis, enabling LLM-driven canary evaluation during rollouts.

### [rollouts-plugin-metric-datadog](https://github.com/argoproj-labs/rollouts-plugin-metric-datadog)

- A metric plugin that gates rollouts on Datadog metric queries (v1 and v2 formulas), monitors, and SLOs, with a shared rate limiter and cache across concurrent analyses.

### [rollouts-plugin-metric-holmesgpt](https://github.com/argoproj-labs/rollouts-plugin-metric-holmesgpt)

- A metric plugin that gates rollouts on a [HolmesGPT](https://holmesgpt.dev) `HealthCheck`: an LLM-backed, natural-language health check evaluated by the HolmesGPT operator. The plugin adds rollout context to the query, including the canary and stable pod selectors, and maps the check's pass/fail/error result onto the measurement phase.

### [rollouts-plugin-metric-honeycomb](https://github.com/argoproj-labs/rollouts-plugin-metric-honeycomb)

- A metric plugin that integrates Honeycomb as an analysis provider for Argo Rollouts.

### [rollouts-plugin-metric-instana](https://github.com/argoproj-labs/rollouts-plugin-metric-instana)

- A metric plugin that integrates IBM Instana as an analysis provider for Argo Rollouts. It enables canary analysis using Instana's application monitoring metrics and custom metric queries.

### [rollouts-plugin-metric-opensearch](https://github.com/argoproj-labs/rollouts-plugin-metric-opensearch)

- The application is an OpenSearch plugin designed for use with the Argo Rollouts plugin system. This plugin enables the integration of OpenSearch metrics into Argo Rollouts, allowing for advanced metric analysis and monitoring during application rollouts.

### [rollouts-opsmx-metric-plugin](https://github.com/argoproj-labs/rollouts-opsmx-metric-plugin)

- An OpsMx plugin that performs logs and metrics analysis for Argo Rollouts.

### [rollouts-plugin-metric-sample-prometheus](https://github.com/argoproj-labs/rollouts-plugin-metric-sample-prometheus)

- This is just a sample plugin that can be used as a starting point for creating your own plugin.
  It is not meant to be used in production. It is based on the built-in prometheus provider.

### [rollouts-plugin-metric-signalfx](https://github.com/argoproj-labs/rollouts-plugin-metric-signalfx)

- A metric plugin that integrates Splunk Observability Cloud (formerly SignalFx) through SignalFlow programs.
