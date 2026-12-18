# Encrypted and external secrets stay separate packages

`pkg/encryptedsecrets` (age files in Git) and `pkg/externalsecrets` (Bitwarden, Infisical, OpenBao) each expose their own `Client` interface and share none. Their call shapes differ: encrypted secrets decrypt a directory and report file paths for change tracking, while external secrets fetch from a provider and can also supply the **Deploy Key**. The encrypted provider is implicit from the file extension, so there is no provider selector flag. A future SOPS backend would plug in behind the same package.

## Considered Options

- One shared secrets interface: rejected because it would force an artificial common signature.
- Names `localsecrets` and `remotesecrets`: replaced by `encryptedsecrets` and `externalsecrets`, which follow GitOps tool vocabulary (SOPS, External Secrets Operator).
