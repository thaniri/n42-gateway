---
title: "Architecture"
linkTitle: "Architecture"
weight: 3
description: >
  How N42 Gateway turns Kubernetes objects into one HAProxy configuration.
---

## One configuration for all objects

N42 Gateway reads Ingress, Gateway API, Service, Secret and ConfigMap objects.
It writes one HAProxy configuration for all of them.
The configuration is the `haproxy.cfg` file, the map files, and the backend files when
[`--backend-shards`]({{% relref "/docs/configuration/command-line#backend-shards" %}}) is set.
HAProxy loads all the files as one configuration.

Objects from different teams share this configuration.
A snippet is a block of HAProxy lines that a user adds with a
[configuration key]({{% relref "/docs/configuration/keys#configuration-snippet" %}}), for example `config-backend`.
N42 Gateway copies each snippet into the configuration.
It does not know if HAProxy accepts the lines.

## One bad object affects all objects

HAProxy accepts or rejects a configuration as a whole.
If one object adds a line that HAProxy rejects, the whole reload fails.
The running HAProxy keeps the old configuration.
No change that needs a reload reaches HAProxy, for any object, until someone fixes the bad object.
A new controller pod cannot start HAProxy.
The user who applied the bad object gets no error, because only the controller logs show the problem.

## Why a partial check is not safe

A check runs `haproxy -c`, the HAProxy command that reads a configuration and reports its errors.
A check of only the object that a user changes looks cheaper, but it is not safe.
The configuration of one object can refer to other parts of the file: other backends, ACLs, userlists, maps and global sections.
A check of one object alone can pass while the whole configuration fails.
So the [admission webhook]({{% relref "/docs/configuration/admission-webhook" %}}) always checks the whole configuration, as it is after the change.
