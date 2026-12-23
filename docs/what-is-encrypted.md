---
title: "What is encrypted"
description: "A plain list of what Levelrail encrypts, with what, and where the keys live: the agent link, stored secrets, the agent CA key, and volume backups. Includes what is left unencrypted on disk."
"og:url": "https://docs.levelrail.com/what-is-encrypted"
---

This page lists what Levelrail encrypts and where the keys sit, so you can judge the host you run it on. For the live view of a running instance, use the Encryption tab in the [Security center](/encryption-view). For who can attack what, see the [threat model](/threat-model).

## The agent link

The control plane and each node agent talk over TLS 1.3 with client certificates (mutual TLS). Each agent presents a certificate issued by the instance's own agent CA, and the control plane checks the certificate chain against that CA and names the node when it rejects one. Agents check the control plane against the CA fingerprint they were enrolled with. Client certificates are requested at the TLS layer and verified in the application, so a rejection can say which node it was.

## Stored secrets

Secret values are encrypted with AES-256-GCM. Each app has its own random data key, and that key is itself wrapped by the instance master key. The master key is read from `APP_MASTER_KEY` or from `master.key` in the data directory. If the master key is lost, the stored secrets cannot be read. Rotation is described in [Master key rotation](/master-key-rotation).

## The agent CA private key

When a master key is loaded, the agent CA private key is stored sealed in the same secrets store, and it is read back once to confirm the stored copy matches before the sealed copy is trusted.

A plain copy of the key is not removed. The file `agent-ca.key.pem` stays in the data directory in clear text, next to `agent-ca.crt.pem`. It is created with owner-only permissions, but it is not encrypted. An installation that has no master key keeps the CA key only in this plain file. Anyone who can read the data directory can read it, so treat the data directory like a secret store: restrict the host, restrict backups of it, and do not copy the directory to places you would not copy a private key. Escrow copies of the key are part of the control plane recovery bundle.

## Volume backups

When backup encryption is on, volume backups are compressed with zstd and encrypted with [age](https://age-encryption.org) on the control plane before upload, so a storage bucket never holds plaintext. The key is a file, `backup-encryption.key` in the data directory by default, and you should keep a copy of it off the machine. The setting and the key file path are `APP_BACKUP_ENCRYPTION` and `APP_BACKUP_ENCRYPTION_KEY_FILE`. See [Prove your backups work](/prove-your-backups-work).

## What this page does not claim

- Disk encryption of the host is not provided by Levelrail. Use your operating system or provider for that.
- The page does not describe traffic to your own apps. Certificates for app domains are covered under [Domains and certificates](/domains).
- A root user on the host can read the master key from memory and the plain CA key file.
