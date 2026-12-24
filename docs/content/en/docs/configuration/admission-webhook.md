---
title: "Admission webhook"
linkTitle: "Admission webhook"
weight: 5
description: >
  Deny changes that would make the HAProxy configuration invalid.
---

Since v0.18. The webhook needs Kubernetes 1.30 or newer.

## What it does

An admission webhook is an HTTPS service that the Kubernetes API server calls before it stores an object.
The N42 Gateway webhook denies a change that makes the HAProxy configuration invalid.
The user sees the error at `kubectl apply` time, and the API server does not store the bad object.
Without the webhook, one bad object blocks the HAProxy reload for all objects.
The [architecture]({{% relref "/docs/architecture" %}}) page explains why.

```mermaid
flowchart LR
    user["User"]
    api["kube-apiserver"]
    vwc["Validating webhook<br/>(ValidatingWebhookConfiguration)"]
    wd["Webhook Deployment<br/>n42-gateway --mode=webhook"]
    ctrl["n42-gateway controller<br/>(with HAProxy)"]

    user -- "1. kubectl apply" --> api
    api -- "2. matching kind?" --> vwc
    vwc -- "3. AdmissionReview" --> wd
    wd -- "4. allow, or deny with reason" --> api
    api -- "5a. denied: error message" --> user
    api -- "5b. allowed: object stored" --> ctrl
```

The applied object is the object that a request creates, updates or deletes.
When the applied object can change the configuration, the webhook builds the whole configuration as it is after the request.
Then it runs `haproxy -c`, the HAProxy command that reads a configuration and reports its errors.
This page names these two steps "the check".
The webhook always checks the whole configuration, because a check of one object alone is not safe.

```mermaid
flowchart TD
    req["AdmissionReview received"]
    watched{"Does the controller watch<br/>the old or the new object?"}
    allow1["Allow without haproxy -c"]
    build["Build the whole configuration<br/>as it is after the request"]
    used{"Did the build use<br/>the applied object?"}
    check{"haproxy -c"}
    allow2["Allow"]
    deny["Deny with a clear message"]

    req --> watched
    watched -- "no" --> allow1
    watched -- "yes" --> build --> used
    used -- "no" --> allow1
    used -- "yes" --> check
    check -- "pass" --> allow2
    check -- "fail" --> deny
```

The webhook runs in its own Deployment, with the code and the command-line options of the controller.
So it renders the same configuration as the controller.
It never reloads HAProxy.

## Turn it on

The webhook is a part of the Helm chart and is off by default.

1. Add the webhook to the values file of your installation, for example `n42-gateway-values.yaml` from [Getting Started]({{% relref "/docs/getting-started" %}}).
   With these values, the webhook makes its own TLS certificate:

    ```yaml
    webhook:
      enabled: true
    ```

    If you want cert-manager to issue the certificate, make sure that cert-manager runs in the cluster.
    Then use these values:

    ```yaml
    webhook:
      enabled: true
      certificate:
        mode: cert-manager
    ```

1. Run the `helm upgrade` command of your installation again.

## Helm values

All values are under `webhook` in the values file of the chart.

| Value                               | Default  | Description |
|-------------------------------------|----------|-------------|
| `enabled`                           | `false`  | Turns the webhook on. When `false`, the chart makes no webhook resources and no certificate. |
| `failurePolicy`                     | `Ignore` | `Ignore` or `Fail`. See [Timeout and failure policy](#timeout-and-failure-policy). |
| `timeoutSeconds`                    | `10`     | From 1 to 30. See [Timeout and failure policy](#timeout-and-failure-policy). |
| `replicaCount`                      | `2`      | Number of webhook pods. |
| `port`                              | `8443`   | HTTPS port of the webhook pods. |
| `certificate.mode`                  | `self-managed` | Who makes the TLS certificate of the webhook: `self-managed` (the webhook) or `cert-manager`. See [Certificate](#certificate). |
| `certificate.certManager.issuerRef` | `{}`     | The cert-manager issuer of the certificate. When empty, the chart creates a self-signed Issuer. |
| `resources`                         | `{}`     | Resource requests and limits of the `webhook` container. |
| `checker.image`                     | `{}`     | Image of the `webhook-checker` container: `registry`, `repository`, `tag` and, optionally, `pullPolicy`. See [HAProxy image of the check](#haproxy-image-of-the-check). |
| `checker.resources`                 | `{}`     | Resource requests and limits of the `webhook-checker` container. |

## Timeout and failure policy

`webhook.timeoutSeconds` is the time that the API server waits for the webhook.
`webhook.failurePolicy` says what happens when the webhook is down, is too slow, or cannot run the check.

With `Ignore`, the default, the API server stores the change without a check.
A bad object can get in while the webhook is down.

With `Fail`, the API server denies the change.
While the webhook is down, the API server then denies every change to the kinds in [What is checked](#what-is-checked), in every namespace.
This includes Services, Secrets and ConfigMaps that N42 Gateway does not use.
The API server cannot know that before it calls the webhook.
A delete is a change too, also the delete of a collection, which is one request that deletes many objects.
So a namespace that you delete stays in `Terminating` until the webhook answers again.
Only the requests that the API server never sends to the webhook still pass.

The webhook stops its check 1 second before the timeout, so that it can answer before the API server gives up.
If the timeout is less than 2 seconds, the webhook stops at half of the timeout.
The webhook then logs an error and follows the failure policy.
With `Fail`, the user sees this message:

```
N42 Gateway could not check Ingress default/app in time (timeout 10s). Try again later, or contact your N42 Gateway admin.
```

## Certificate

The API server calls the webhook over HTTPS, so the webhook needs a TLS certificate that the API server trusts.
`webhook.certificate.mode` says who makes the certificate.

With `self-managed`, the default, the webhook makes and renews its own certificate.
A webhook pod creates the Secret of the certificate in the namespace of the release when the Secret does not exist.
The name of the Secret is the name of the webhook Deployment and `-tls`.
The Secret holds a CA (certificate authority, a certificate that signs other certificates) and the server certificate of the webhook.
The webhook writes the CA to the `caBundle` field of its ValidatingWebhookConfiguration, so that the API server trusts the server certificate.

The CA is valid for 10 years, and the server certificate for 1 year.
The webhook renews each of them 90 days before it expires.

Each webhook pod watches the Secret, and writes the server certificate and its key to a directory in memory.
The pod does not mount the Secret, so the key of the CA is never in a file of the pod.
A webhook pod is ready only when it has the files of the certificate, a few seconds after the webhook starts.

At its first start and after a new certificate, the webhook logs errors with the text `the object has been modified`, `secret is not well-formed` or `private key does not match public key`.
These errors are expected and need no action.

The Secret is not a part of the Helm release.
The webhook makes the ValidatingWebhookConfiguration the owner of the Secret, also when the Secret existed before the webhook started.
So Kubernetes deletes the Secret together with the ValidatingWebhookConfiguration, for example at `helm uninstall`.
If the ValidatingWebhookConfiguration comes back, the webhook makes a new Secret.

To replace the certificate, delete the Secret:

```
kubectl --namespace <release namespace> delete secret <webhook name>-tls
```

The webhook makes a new Secret, with a new CA, in less than two minutes.
After a new CA, the calls of the API server to the webhook can fail for a few seconds, until every pod serves the new certificate.
The API server follows the failure policy for these calls.

With `cert-manager`, cert-manager makes and renews the certificate, and writes the CA to the ValidatingWebhookConfiguration.
The webhook only reads the files of the certificate.
cert-manager keeps the Secret after `helm uninstall`.
A later installation with `self-managed` uses this Secret and sets its owner, so the next `helm uninstall` deletes it.

### Change the certificate mode

You can change `webhook.certificate.mode` of an installation that runs.
The new mode first uses the Secret of the old mode.

From `cert-manager` to `self-managed`:

1. Run `helm upgrade` with `webhook.certificate.mode=self-managed`.
   The webhook writes a new CA and a new server certificate to the Secret of cert-manager.
   With `failurePolicy: Fail`, the API server denies changes for up to about 20 seconds during the rolling update of the webhook pods.
1. Delete the Secret, with the `kubectl delete secret` command above.
   The certificate and the annotations of cert-manager go with it, and the webhook makes a new Secret.

From `self-managed` to `cert-manager`:

1. Make sure that cert-manager runs in the cluster.
1. Run `helm upgrade` with `webhook.certificate.mode=cert-manager`.
   cert-manager keeps the certificate that the webhook made.
1. Delete the Secret, with the same command.
   cert-manager then makes a new Secret with its own certificate.

## Your own RBAC rules

With `rbac.create: false`, the chart makes no ClusterRole and no Role for the webhook.
You must then grant the rules to the service account of the webhook yourself.
The service account has the name of the webhook Deployment.

This command prints the ClusterRole for your certificate mode:

```
helm template n42 n42/n42-gateway --set webhook.enabled=true --set webhook.certificate.mode=<mode> --show-only templates/webhook-clusterrole.yaml
```

With `certificate.mode: self-managed`, the webhook also needs these rules in a Role in the namespace of the release:

| API group   | Resource  | Verbs    | Object name |
|-------------|-----------|----------|-------------|
| `""` (core) | `secrets` | `create` | All. RBAC cannot limit a create to one name |
| `""` (core) | `secrets` | `update` | `<webhook name>-tls` |

In this mode, the chart always makes a ValidatingAdmissionPolicy and its binding, also with `rbac.create: false`.
The policy lets the service account of the webhook create only the Secret `<webhook name>-tls` with the type `Opaque`.
[Security](#security) explains why.

## What is checked

The API server calls the webhook for CREATE, UPDATE and DELETE requests of these kinds, in every namespace:

- Ingress and IngressClass
- Service, Secret and ConfigMap
- Gateway, GatewayClass, HTTPRoute, TLSRoute, TCPRoute and ReferenceGrant

The webhook allows a request without running `haproxy -c` when the applied object cannot change the configuration.
If the controller does not watch the object, for example an Ingress of another class, the webhook does not build the configuration.
For a Service, Secret, ConfigMap or ReferenceGrant, the webhook builds the configuration first.
If the build did not read the object, for example a Secret that no Ingress or Gateway uses, the webhook skips `haproxy -c`.

The API server never sends these requests to the webhook:

- Changes to EndpointSlice, Endpoints and Pod objects. So a Deployment that scales up or down never reaches the webhook.
- Updates that change no `spec`, `data`, label or annotation, for example a status update.
- Helm release Secrets and service account token Secrets.
- Writes of the controller, for example ACME Secrets.
- Changes to the Secrets of the webhook certificate. These are the Secrets in the namespace of the release with a name that starts with the name of the webhook Deployment and `-`. So the webhook or cert-manager can write the certificate while the webhook is down, also with `Fail`. The delete of a collection of Secrets is not in this group.
- Deletes of the objects of the Helm release, so that `helm uninstall` works also with `Fail`. These are the objects with the labels `app.kubernetes.io/managed-by: Helm` and `app.kubernetes.io/instance: <release name>` in the namespace of the release, and the IngressClass and GatewayClass objects with these labels. Do not let tenants write in the namespace of the release.

## HAProxy image of the check

The check must use the HAProxy version that serves traffic, because another version can accept or reject other keywords.
The `webhook-checker` container of the webhook pod runs `haproxy -c`.
The chart picks its image from the way that HAProxy runs:

| How HAProxy runs                                          | Image of `webhook-checker` |
|-----------------------------------------------------------|----------------------------|
| Embedded in the controller image (default)                | The controller image |
| Separate container, with `controller.haproxy.enabled`     | `controller.haproxy.image` |
| Outside the chart, with your own [`--master-socket`]({{% relref "command-line#master-socket" %}}) | `webhook.checker.image`, which you must set |

`webhook.checker.image`, when set, always wins.
The image only needs `haproxy` in its `PATH`.

## Error messages

A deny message shows the section of the configuration, the objects that built the section, and the error text of HAProxy.
This is the message when the error comes from the applied object:

```
Error from server (Forbidden): error when applying "app.yaml": admission webhook
"validate.n42-gateway.github.io" denied the request:
N42 Gateway rejected Ingress default/app: the HAProxy configuration would be invalid.
  backend default_app_8080 (from Ingress default/app):
    line: bogus-keyword 1
    error: unknown keyword 'bogus-keyword' in 'backend' section
Nothing was changed. Fix the object and apply it again.
```

This is the message when the error comes from another object:

```
N42 Gateway rejected HTTPRoute team-b/api: the HAProxy configuration would be invalid.
  backend team-a_app_8080 (from Ingress team-a/app):
    error: unknown keyword 'bogus-keyword' in 'backend' section
This error comes from Ingress team-a/app, not from HTTPRoute team-b/api.
Contact the owner of that object, or your N42 Gateway admin.
```

The `line:` field is the configuration line that HAProxy rejected.
The message shows it only when the applied object built the section, and every object that built the section is in the same namespace.
A section of another namespace can hold secrets, such as passwords or tokens.
The message shows at most 10 errors and the number of the others.

## Security

The check runs HAProxy on configuration that users write, and HAProxy configuration can load Lua code.
Anyone who can connect to the webhook port can send a request, with no Kubernetes credentials.
In ingress-nginx, a webhook of this kind let an attacker read every Secret in the cluster (CVE-2025-1974).

The webhook limits this risk:

- `haproxy -c` runs only in the `webhook-checker` container. That container has no service account token. It runs as non-root, with a read-only root filesystem and the `RuntimeDefault` seccomp profile.
- The `webhook-checker` container drops all capabilities except `NET_BIND_SERVICE`. The `haproxy` file of the controller image carries this capability, and the kernel does not start it in a container that drops the capability. The container does not allow privilege escalation, so no process in it gets the capability.
- No private key from a Secret reaches that container. The webhook writes a placeholder certificate and key in the place of each one.
- An admission request never causes a write to the cluster. The code that builds the configuration uses a client that cannot write.
- The webhook writes only its own certificate, and only with `certificate.mode: self-managed`. Its service account can create and update the Secret of the certificate, and update its own ValidatingWebhookConfiguration. RBAC allows each update for one object name only. RBAC cannot limit a create to one name or one type, and a Secret of the type `kubernetes.io/service-account-token` gives the token of another service account of the namespace. So the chart adds a ValidatingAdmissionPolicy, a rule that the API server applies itself: the service account of the webhook can create only the Secret of the certificate, with the type `Opaque`. With `certificate.mode: cert-manager`, the webhook has read-only access to the cluster.

Some risk remains:

- A caller that reaches the webhook port can run code in the `webhook-checker` container. That container has network access.
- Code that runs in the `webhook` container can read every Secret of the cluster, in both certificate modes. The webhook needs this right to build the configuration.
- With `certificate.mode: self-managed`, the `webhook` container can update its own ValidatingWebhookConfiguration. Code that runs in this container can change the rules, the URL and the failure policy. That can turn the check off, or make the API server deny changes in the whole cluster.
- With `certificate.mode: self-managed`, the Secret of the certificate holds the private key of the CA. Anyone who can read this Secret can sign a certificate that the API server trusts for this webhook.
- The `webhook-checker` container can read the users of [`auth-secret`]({{% relref "keys#auth-basic" %}}), which are a part of the configuration. A `<user>:<password-hash>` entry gives the password hash. A `<user>::<password>` entry gives the password in plain text.
- The `webhook-checker` container can read the CA certificates and the CRL files, which are public data. A Secret with `tls.crt`, `tls.key` and `ca.crt` together is different: its file holds only the placeholder.
- The `webhook-checker` container can read the files of `controller.customFiles` and the volumes of `controller.extraVolumeMounts`. `haproxy -c` must read the files that the configuration names. The container mounts them read-only. An error of HAProxy can quote a part of such a file, and the deny message shows the error to the user.
- A deny message to a tenant (a team that owns the objects of a namespace) can show a line that the admin wrote.

Do not put secrets in the files of `controller.customFiles` or in the volumes of `controller.extraVolumeMounts`.
Do not put secrets in the `config-backend` key of the global ConfigMap.
Do not give a backend in `config-sections` the name of a tenant backend.
Lines from these two places can appear in the deny message of a tenant.

Allow only the API server to connect to the webhook port.
This NetworkPolicy does that in the namespace of the webhook.
Replace `<control plane CIDR>` with the IP range that the API server of your cluster connects from:

```yaml
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: n42-gateway-webhook
spec:
  podSelector:
    matchLabels:
      app.kubernetes.io/name: n42-gateway-webhook
  policyTypes: ["Ingress"]
  ingress:
    - from:
        - ipBlock:
            cidr: <control plane CIDR>
      ports:
        - port: 8443
```

## Known limits

- The webhook does not check objects that existed before you turned it on.
- While the stored configuration is invalid, the webhook denies every request that it checks. This includes the delete of an object that did not cause the error, so a namespace that you delete can stay in `Terminating`. See [Emergency procedure](#emergency-procedure).
- Each webhook pod checks one request at a time. A request that waits longer than the timeout follows the failure policy.
- The API server calls the webhook one time for each object of a collection delete. A delete of many checked objects (about 800 in a test) can reach the 60-second limit of the API server. Run the delete again, or delete the objects one by one.
- The webhook renders the peers section and the `node` and `auto` [IP modes]({{% relref "command-line#ip-mode" %}}) from its own pod, not from the controller pods. This does not change whether HAProxy accepts the configuration.

## Emergency procedure

If the stored configuration is already invalid, the webhook denies every change.
This can happen when bad objects existed before the webhook was turned on, or got in while the webhook was down with `failurePolicy: Ignore`.
If only one such object exists, fixing or deleting it is allowed.
If two or more exist, each fix is denied because the other bad object is still there.
To recover:

1. Turn the webhook off: `helm upgrade ... --set webhook.enabled=false`, or `kubectl delete validatingwebhookconfiguration <name>`.
   With `failurePolicy: Fail` and the webhook down, the API server can deny the `helm upgrade` too, so use the `kubectl delete` command then.
1. Fix or delete the bad objects. The deny messages and the controller logs name them.
1. Check that the controller reloads with no errors.
1. Turn the webhook on again.
   After a `kubectl delete` with `certificate.mode: self-managed`, run `helm upgrade` and then `kubectl --namespace <release namespace> rollout restart deployment <webhook name>`.
   The delete also removed the Secret of the certificate, and pods that already run make a new one only at their one-minute timer (up to 86 seconds in tests, 3 seconds with the restart).
