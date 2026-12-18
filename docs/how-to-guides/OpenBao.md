# OpenBao Secrets Manager

Configure [OpenBao](https://openbao.org/docs/) as an external secrets provider. ComposeFlux reads KV v2 secret entries from
the configured paths and exposes each value under its key name.

## 1. Store secrets in KV v2

ComposeFlux reads from a KV v2 secrets engine. The default mount path is `secret`; set `OPENBAO_MOUNT_PATH` if the
engine is mounted elsewhere.

Store the keys referenced by the stacks in one entry, for example `secret/composeflux`:

```bash
bao kv put secret/composeflux \
  DATABASE_PASSWORD=change-me \
  API_KEY=change-me
```

To fetch the Git deploy key from OpenBao, store the private key content under a key such as `SSH_PRIVATE_KEY`. See
[Store the key in a secrets manager](GithubDeployKeys.md#store-the-key-in-a-secrets-manager).

Set `OPENBAO_SECRET_PATH` to the path of the entry, without the mount path. Leading and trailing slashes are ignored.

Use a comma-separated list to read several entries, for example `shared,apps/prod`:

- If an entry cannot be read, ComposeFlux logs a warning and continues with the other entries.
- If every entry fails, the fetch fails.
- If the same key exists in several entries, the last entry's value takes precedence.

Only scalar values (strings, numbers, and booleans) become environment variables. Nested maps and lists are skipped with
a warning.

## 2. Create a policy

Create a read-only policy covering each secret entry and its metadata path:

```hcl
# composeflux.hcl
path "secret/data/composeflux" {
  capabilities = ["read"]
}
```

```bash
bao policy write composeflux-policy composeflux.hcl
```

Add a block for every path listed in `OPENBAO_SECRET_PATH`. If you use several entries, each needs its own
`secret/data/<path>` rule.

## 3. Choose an authentication method

### Token auth

Token auth is the default when `OPENBAO_AUTH_METHOD` is unset or `token`. Create a token with the policy and copy its
value:

```bash
bao token create -policy=composeflux-policy
```

```bash
OPENBAO_ADDR=https://openbao.example.com:8200
OPENBAO_TOKEN=<token>
OPENBAO_SECRET_PATH=composeflux
```

Tokens are static credentials; use a long-lived or periodic token and replace it when it expires. Use AppRole or
Kubernetes auth for automatic token renewal.

### AppRole auth

Enable AppRole and create a role bound to the policy:

```bash
bao auth enable approle
bao write auth/approle/role/composeflux \
  token_policies=composeflux-policy \
  token_ttl=1h \
  token_max_ttl=24h
```

Read the role ID and generate a secret ID:

```bash
bao read -field=role_id auth/approle/role/composeflux/role-id
bao write -f -field=secret_id auth/approle/role/composeflux/secret-id
```

```bash
OPENBAO_ADDR=https://openbao.example.com:8200
OPENBAO_AUTH_METHOD=approle
OPENBAO_ROLE_ID=<role-id>
OPENBAO_SECRET_ID=<secret-id>
OPENBAO_SECRET_PATH=composeflux
```

ComposeFlux renews the login token in the background and logs in again with the role ID and secret ID when renewal
ends.

### Kubernetes auth

Enable Kubernetes auth and create a role for the ComposeFlux service account:

```bash
bao auth enable kubernetes
bao write auth/kubernetes/config \
  kubernetes_host="https://kubernetes.default.svc:443"
bao write auth/kubernetes/role/composeflux \
  bound_service_account_names=composeflux \
  bound_service_account_namespaces=default \
  token_policies=composeflux-policy
```

When OpenBao runs outside Kubernetes, also pass `token_reviewer_jwt` and `kubernetes_ca_cert` to
`auth/kubernetes/config`.

```bash
OPENBAO_ADDR=https://openbao.example.com:8200
OPENBAO_AUTH_METHOD=kubernetes
OPENBAO_KUBERNETES_ROLE=composeflux
OPENBAO_SECRET_PATH=composeflux
```

ComposeFlux reads the service account JWT from `OPENBAO_KUBERNETES_TOKEN_PATH` (default
`/var/run/secrets/kubernetes.io/serviceaccount/token`), renews the login token in the background, and reads the JWT
again when it logs in again.

## 4. Configure ComposeFlux

Set the OpenBao variables on the ComposeFlux container. When OpenBao runs in the same Docker network, use its service
name in `OPENBAO_ADDR`:

```yaml
services:
  composeflux:
    image: ghcr.io/veerendra2/composeflux:latest
    environment:
      GIT_REPO_URL: ${GIT_REPO_URL}
      STACK_PATH: stacks
      OPENBAO_ADDR: http://openbao:8200
      OPENBAO_AUTH_METHOD: approle
      OPENBAO_ROLE_ID: ${OPENBAO_ROLE_ID}
      OPENBAO_SECRET_ID: ${OPENBAO_SECRET_ID}
      OPENBAO_SECRET_PATH: composeflux
      # Optional
      # OPENBAO_MOUNT_PATH: secret
      # OPENBAO_CA_CERT: /etc/ssl/openbao-ca.pem
      # GIT_DEPLOY_KEY_SECRET_REF: SSH_PRIVATE_KEY
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - compose-stack:/opt/compose-stack
    networks:
      - openbao

networks:
  openbao:
    external: true

volumes:
  compose-stack:
```

For a Kubernetes deployment, mount the service account token at the default path and set the variables:

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: composeflux
spec:
  selector:
    matchLabels:
      app: composeflux
  template:
    metadata:
      labels:
        app: composeflux
    spec:
      serviceAccountName: composeflux
      containers:
        - name: composeflux
          image: ghcr.io/veerendra2/composeflux:latest
          env:
            - name: GIT_REPO_URL
              value: git@github.com:user/stacks-repo.git
            - name: STACK_PATH
              value: stacks
            - name: OPENBAO_ADDR
              value: https://openbao.example.com:8200
            - name: OPENBAO_AUTH_METHOD
              value: kubernetes
            - name: OPENBAO_KUBERNETES_ROLE
              value: composeflux
            - name: OPENBAO_SECRET_PATH
              value: composeflux
          volumeMounts:
            - name: docker-socket
              mountPath: /var/run/docker.sock
      volumes:
        - name: docker-socket
          hostPath:
            path: /var/run/docker.sock
```

When OpenBao uses a private CA, mount the CA certificate into the container and set `OPENBAO_CA_CERT` to its path.

## Use the values

Reference the keys in a stack's Compose file:

```yaml
services:
  app:
    image: myapp:latest
    environment:
      DATABASE_PASSWORD: ${DATABASE_PASSWORD}
      API_KEY: ${API_KEY}
```

Keys that are not referenced are not passed to containers. After changing a secret in OpenBao, run `composeflux sync` to
apply it.
