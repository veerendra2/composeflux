# Infisical Secrets Manager

Configure [Infisical](https://infisical.com/docs) as an external secrets provider. ComposeFlux fetches secrets from the
configured project, environment, and the paths listed by each stack, and exposes each value under its secret key name.

## 1. Create a project

1. Sign in to Infisical.
2. Open the **Overview** tab.
3. Click **Add New Project** and create a project for ComposeFlux.

![Adding a new project in Infisical](../assets/infisical-create-project.png)

## 2. Choose an environment

ComposeFlux uses `INFISICAL_ENVIRONMENT`, so an environment slug is required.

1. Open the project.
2. Create or select an environment, for example `prod`.
3. Note the environment slug.

![Infisical environment slug](../assets/infisical-env-slug.png)

## 3. Add secrets

Add the keys referenced by the stacks, for example `DATABASE_PASSWORD` or `API_KEY`.

To fetch the Git deploy key from Infisical, create a secret named `SSH_PRIVATE_KEY` and copy the private key content.
See [Store the key in a secrets manager](GithubDeployKeys.md#store-the-key-in-a-secrets-manager).

![Infisical SSH_PRIVATE_KEY secret](../assets/infisical-ssh-key.png)

## 4. List secret paths on each stack

Put the secrets under one or more folders and list those paths in each stack that needs them using the
`composeflux.external-secrets.path` label:

```yaml
services:
  app:
    image: myapp:latest
    labels:
      composeflux.external-secrets.path: "/generic,/apps/prod"
```

- A stack without the label receives no external secrets.
- Multiple paths are comma-separated; if the same key exists in several paths, the last path's value takes precedence.
- If a path cannot be read, ComposeFlux logs a warning and continues with the other paths. If every path fails, the
  stack is skipped for that pass.
- Services in the same stack may repeat the label with the same value; conflicting values are rejected.

A common layout puts shared secrets in `/generic` and environment overrides in `/apps/prod`.

`INFISICAL_SECRET_PATH` does not select stack secrets. It is the comma-separated list of paths searched for
`GIT_DEPLOY_KEY_SECRET_REF`; the first path containing the key is used. The default is `/`.

![Infisical secret folders](../assets/infisical-folders.png)

## 5. Create a machine identity

1. Open **Project Settings**, then **Access Control**, then **Machine Identities**.
2. Click **Add Machine Identity to Project**.
3. Enter a name and set the role to **Viewer**.

![Infisical machine identity with project access](../assets/infisical-machine-identity.png)

## 6. Create client credentials

1. Open the machine identity.
2. In the **Authentication** tab, expand **Universal Auth**.
3. Click **Add Client Secrets**.
4. Copy the client ID and client secret.

![Infisical Universal Auth client secrets](../assets/infisical-client-secrets.png)

## 7. Configure ComposeFlux

```bash
INFISICAL_CLIENT_ID=<client-id>
INFISICAL_CLIENT_SECRET=<client-secret>
INFISICAL_ENVIRONMENT=prod
INFISICAL_PROJECT_ID=<project-id>

# Optional
# INFISICAL_SECRET_PATH=/        # paths searched for GIT_DEPLOY_KEY_SECRET_REF
# INFISICAL_SITE_URL=https://app.infisical.com
# GIT_DEPLOY_KEY_SECRET_REF=SSH_PRIVATE_KEY
```

The project ID is shown in the project settings.

![Infisical project ID in the project settings](../assets/infisical-project-id.png)

## Use the values

Reference the keys in a stack's Compose file and add the label so the stack receives external secrets:

```yaml
services:
  app:
    image: myapp:latest
    labels:
      composeflux.external-secrets.path: "/generic,/apps/prod"
    environment:
      DATABASE_PASSWORD: ${DATABASE_PASSWORD}
      API_KEY: ${API_KEY}
```

Keys that are not referenced are not passed to containers. After changing a secret in Infisical, run
`composeflux sync` to apply it.
