import { describe, expect, it } from 'vitest'
import { canReuseCredentials, selectStorage, storageForm, storageRequest } from './storageForm'

const saved = {
    enabled: true, provider: 'R2', region: '', bucket: 'images', accountId: 'example',
    endpoint: '', publicUrl: 'https://files.example.org', credentialsConfigured: true,
}

describe('object storage settings', () => {
    it('keeps the credential fields empty and permits changes to the public URL', () => {
        const form = { ...storageForm(saved), publicUrl: 'https://cdn.example.org' }
        expect(canReuseCredentials(saved, form)).toBe(true)
        expect(JSON.stringify(storageRequest(form))).not.toMatch(/accessKey|secretKey/)
        expect(canReuseCredentials(saved, { ...form, endpoint: 'https://s3.example.org' })).toBe(false)
        expect(canReuseCredentials(saved, { ...form, accountId: 'another' })).toBe(false)
        expect(canReuseCredentials(saved, { ...form, bucket: 'other' })).toBe(false)
    })

    it('resets provider-specific fields and restores the saved target when switching back', () => {
        const rustfs = selectStorage(saved, 'RUSTFS')
        expect(rustfs).toMatchObject({ enabled: true, region: 'us-east-1', bucket: '', accountId: '', publicUrl: '' })
        expect(canReuseCredentials(saved, rustfs)).toBe(false)
        expect(selectStorage(saved, 'R2')).toEqual(storageForm(saved))
    })

    it('sends only the disable flag and allows re-enabling the same stored target', () => {
        expect(storageRequest(selectStorage(saved, 'NONE'))).toEqual({ enabled: false })
        const disabled = { ...saved, enabled: false }
        expect(canReuseCredentials(disabled, selectStorage(disabled, 'R2'))).toBe(true)
    })
})
