export type StorageForm = Required<API.ObjectStorageConfigSaveDTO>
export type StorageProvider = StorageForm['provider']

export function storageForm(saved: API.ObjectStorageConfigVO = {}): StorageForm {
    return {
        enabled: saved.enabled ?? false,
        provider: saved.provider === 'R2' || saved.provider === 'RUSTFS' ? saved.provider : 'COS',
        bucket: saved.bucket ?? '',
        region: saved.region ?? '',
        endpoint: saved.endpoint ?? '',
        accountId: saved.accountId ?? '',
        publicUrl: saved.publicUrl ?? '',
        accessKey: '',
        secretKey: '',
    }
}

export function selectStorage(saved: API.ObjectStorageConfigVO, provider: StorageProvider | 'NONE'): StorageForm {
    if (provider === 'NONE') return { ...storageForm(saved), enabled: false }
    if (provider === saved.provider) return { ...storageForm(saved), enabled: true }
    return { ...storageForm(), enabled: true, provider, region: provider === 'RUSTFS' ? 'us-east-1' : '' }
}

export function canReuseCredentials(saved: API.ObjectStorageConfigVO, form: StorageForm): boolean {
    return !!saved.credentialsConfigured && saved.provider === form.provider
        && saved.bucket === form.bucket.trim() && saved.region === form.region.trim()
        && saved.endpoint === form.endpoint.trim().replace(/\/+$/, '')
        && saved.accountId === form.accountId.trim()
}

export function storageRequest(form: StorageForm): API.ObjectStorageConfigSaveDTO {
    if (!form.enabled) return { enabled: false }
    const { accessKey, secretKey, ...fields } = form
    return {
        ...fields,
        accessKey: accessKey.trim() || undefined,
        secretKey: secretKey.trim() || undefined,
    }
}
