---
title: Adopt an existing directory or ZFS filesystem
description: Serve files that already live in a host directory or a ZFS filesystem to pods, in place and without copying, through a PVC annotation and the opt-in file driver.
---

If your files already live in a directory or a ZFS filesystem on a storage node, pillar-csi can serve them to pods where they are. You create a PVC with an annotation that names the source. pillar-csi copies nothing, and deleting the volume leaves the source and its data in place.

Adoption ships in 0.5.4 and is off by default. It runs under a second CSI driver name, `files.pillar-csi.bhyoo.com`, from the same Helm release. Volumes of the default driver, `pillar-csi.bhyoo.com`, do not change when you turn it on.

For block volumes, see [Import a zvol](/docs/how-to/import-zvol/) and [Adopt an existing LVM logical volume](/docs/how-to/import-lv/).

## What adoption does and does not do

- It never creates, formats, resizes or deletes the source, and it never changes the source's owner, permissions, ACLs, quota or ZFS properties. Pods with write access still change the files.
- The PVC must request exactly the size of the quota already set on the source. A source without a finite quota is refused.
- Expansion is refused.
- The driver sets `fsGroupPolicy: None`, so Kubernetes does not change file ownership for a pod's `fsGroup`. Run the pod as a user that can already read and write the files.

## Choose how pods reach the files

The access mode of the claim decides the path:

| Access mode | Path | Pods run on |
|---|---|---|
| `ReadWriteOnce`, `ReadWriteOncePod` | Direct mount on the storage node | The storage node only |
| `ReadWriteMany`, `ReadOnlyMany` | NFSv4.2 from the storage node | Any node with kernel NFS client support |

To use the files from another node, request `ReadWriteMany` even if only one pod needs them. A class with `localAttach: true` accepts only the first row. The `PillarProtocol` is NFSv4.2 in both cases.

## Prepare the source

### A directory on XFS or ext4

The directory needs a project quota. Its filesystem must be mounted with the `prjquota` option, and the directory must sit strictly below the root you will give to pillar-csi. This example uses `/srv/pillar` as the root and mount point, `/srv/pillar/app-data` as the source, `42` as an unused project ID, and a 20 GiB limit.

On XFS:

```sh
sudo xfs_quota -x \
  -c 'project -s -p /srv/pillar/app-data 42' \
  -c 'limit -p bhard=20g 42' \
  /srv/pillar
```

On ext4, the filesystem also needs the `project` and `quota` features. `setquota` counts in KiB:

```sh
sudo chattr -R -p 42 /srv/pillar/app-data
sudo find /srv/pillar/app-data -type d -exec chattr +P {} +
sudo setquota -P 42 0 20971520 0 0 /srv/pillar
```

On the first claim, the agent walks the directory without changing it and refuses the claim unless all of these hold:

- Every directory and regular file carries the project ID, and directories pass it on to new files.
- Every hard link of a file or symlink is inside the source.
- Nothing outside the source, and no symlink, is charged to the project.

### A ZFS filesystem

The dataset must sit directly below the pool and parent dataset that you give to pillar-csi, and it needs a finite `refquota` or `quota`:

```sh
sudo zfs set refquota=20G tank/k8s/existing-dataset
```

`refquota` limits only the dataset's own data, while `quota` also counts its snapshots, child datasets and `refreservation`. The simplest setup is `refquota` alone. The claim is refused if:

- `quota` is set without `refquota`, or is smaller than it, and snapshots, child datasets or a `refreservation` already use space;
- `quota` is equal to or larger than `refquota`, but too small to hold `refquota` plus the space those already use;
- a parent dataset has a `quota` smaller than the claim;
- a child filesystem of the dataset is mounted.

## Turn on the file driver

Add the file driver and the backend to your Helm values. Keep the `agent.backends` entries you already have. Add only the backend you need:

```yaml
# values.yaml
fileDriver:
  enabled: true
  nfs:
    enabled: true # serve directories over NFS; not needed for ReadWriteOnce claims

agent:
  backends:
    - directory:
        logicalPool: existing-files
        hostRoot: /srv/pillar
    - zfs:
        volumeType: dataset
        pool: tank
        parentDataset: k8s
```

`fileDriver.nfs.enabled` applies to directories. A ZFS `dataset` backend always starts the NFS server on the storage node.

```sh
helm upgrade --install pillar-csi oci://ghcr.io/isac322/charts/pillar-csi \
  --version 0.5.4 \
  --namespace pillar-csi --create-namespace \
  -f values.yaml
```

For the NFS path, the storage node also needs `nfsd` and persistent, exportable backing for the export root. See [NFS persistent backing](/docs/reference/prerequisites/#nfs-persistent-backing).

If you use [mTLS with your own Secrets](/docs/how-to/configure-mtls/#option-2-your-own-secrets), the file driver needs one more client certificate. With cert-manager, the chart issues it for you.

## Describe the storage

Create one store per backend. Each store must repeat the values of its `agent.backends` entry:

```yaml
apiVersion: pillar-csi.bhyoo.com/v1alpha1
kind: PillarAgent
metadata:
  name: storage-1
spec:
  nodeRef:
    name: storage-1
---
apiVersion: pillar-csi.bhyoo.com/v1alpha1
kind: PillarStore
metadata:
  name: existing-files
spec:
  agentRef: storage-1
  backend:
    directory:
      logicalPool: existing-files
      hostRoot: /srv/pillar
---
apiVersion: pillar-csi.bhyoo.com/v1alpha1
kind: PillarStore
metadata:
  name: existing-datasets
spec:
  agentRef: storage-1
  backend:
    zfs:
      volumeType: dataset
      pool: tank
      parentDataset: k8s
---
apiVersion: pillar-csi.bhyoo.com/v1alpha1
kind: PillarProtocol
metadata:
  name: file-nfs
spec:
  protocol:
    nfs:
      version: "4.2"
      port: 2049
      acl: true
      squash: root
```

Then create a class. `csiDriver` selects the file driver:

```yaml
apiVersion: pillar-csi.bhyoo.com/v1alpha1
kind: PillarStorageClass
metadata:
  name: existing-files-rwx
spec:
  csiDriver: files.pillar-csi.bhyoo.com
  storeRef: existing-files
  protocolRef: file-nfs
  localAttach: false
  storageClass:
    name: existing-files-rwx
    reclaimPolicy: Retain
    volumeBindingMode: WaitForFirstConsumer
```

This class also serves `ReadWriteOnce` claims, as direct mounts on the storage node. To allow nothing else, set `localAttach: true`. For the ZFS filesystem, set `storeRef: existing-datasets`.

## Claim the source

Name the source in one annotation, and request exactly its quota:

```yaml
apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: shared-app-data
  annotations:
    pillar-csi.bhyoo.com/import-directory: /srv/pillar/app-data
spec:
  storageClassName: existing-files-rwx
  accessModes: [ReadWriteMany]
  volumeMode: Filesystem
  resources:
    requests:
      storage: 20Gi
```

For a ZFS filesystem, use the full dataset name instead:

```yaml
metadata:
  annotations:
    pillar-csi.bhyoo.com/import-zfs-dataset: tank/k8s/existing-dataset
```

A claim can carry only one import annotation.

The class uses `WaitForFirstConsumer`, so the claim stays `Pending` until a pod uses it. pillar-csi checks the source only then. If the claim is still `Pending` after you create the pod, `kubectl describe pvc shared-app-data` shows why the source was refused.

## While the volume exists

pillar-csi records the source's identity: the filesystem UUID, root inode and project ID of a directory, or the GUID of a dataset. It checks that identity and the quota again on retries and later operations. If you replace the directory, change its quota or project ID, or move the configured root, those operations are refused.

Kubernetes volume metrics show only the total size of an adopted source, not how full it is. Watch the quota on the storage node instead.

Deleting the volume ends its NFS export and removes it from pillar-csi. The original directory or dataset stays. This differs from an [imported zvol](/docs/how-to/import-zvol/), which `reclaimPolicy: Delete` destroys.

## Reuse a retained volume

With `reclaimPolicy: Retain`, you can bind the same PV to a new claim. After the old PVC is gone, clear its reference:

```sh
kubectl patch pv <pv-name> --type=json \
  -p='[{"op":"remove","path":"/spec/claimRef"}]'
```

Then create a PVC with the same class and size that names the PV:

```yaml
spec:
  storageClassName: existing-files-rwx
  volumeName: <pv-name>
```

Keep the PV's CSI driver and volume handle as they are.

See [Annotations](/docs/reference/annotations/#existing-filesystem-adoption-annotations) for the exact rules of each annotation.
