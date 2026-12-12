import { useCallback, useEffect, useState, type FormEvent } from 'react'
import { Check, CircleOff, Cloud, Cloudy, KeyRound, Loader2, Server } from 'lucide-react'
import { toast } from 'sonner'
import { getObjectStorageConfig, saveObjectStorageConfig } from '@/api/sysConfig'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { cn } from '@/lib/utils'
import { showRequestError } from '@/request'
import { canReuseCredentials, selectStorage, storageForm, storageRequest, type StorageForm } from './storageForm'

const providers = [
    { id: 'NONE', label: '不启用', icon: CircleOff },
    { id: 'COS', label: '腾讯云 COS', icon: Cloud },
    { id: 'R2', label: 'Cloudflare R2', icon: Cloudy },
    { id: 'RUSTFS', label: 'RustFS', icon: Server },
] as const

type Field = Exclude<keyof StorageForm, 'enabled' | 'provider'>

export default function ObjectStoragePanel() {
    const [saved, setSaved] = useState<API.ObjectStorageConfigVO>()
    const [form, setForm] = useState(() => storageForm())
    const [loading, setLoading] = useState(true)
    const [saving, setSaving] = useState(false)

    const load = useCallback(async () => {
        setLoading(true)
        try {
            const { data } = await getObjectStorageConfig()
            if (!data.data) throw new Error('未获取到对象存储配置')
            setSaved(data.data)
            setForm(storageForm(data.data))
        } catch (error) {
            showRequestError(error, '获取对象存储配置失败')
        } finally {
            setLoading(false)
        }
    }, [])

    useEffect(() => { void load() }, [load])

    if (loading) return <div className="flex items-center gap-2 p-5 text-sm text-muted-foreground"><Loader2 className="size-4 animate-spin" />加载配置中…</div>
    if (!saved) return <div className="p-5"><Button variant="outline" onClick={load}>重新加载</Button></div>

    const selected = form.enabled ? form.provider : 'NONE'
    const cos = selected === 'COS'
    const r2 = selected === 'R2'
    const reuse = canReuseCredentials(saved, form)
    const requireKeys = !reuse || !!(form.accessKey.trim() || form.secretKey.trim())
    const original = storageForm(saved)
    const dirty = (Object.keys(original) as (keyof StorageForm)[]).some((key) => form[key] !== original[key])
    const savedLabel = providers.find((item) => item.id === saved.provider)?.label

    const save = async (event: FormEvent) => {
        event.preventDefault()
        if (!dirty || saving) return
        setSaving(true)
        try {
            const { data } = await saveObjectStorageConfig(storageRequest(form))
            if (!data.data) throw new Error('保存对象存储配置失败')
            setSaved(data.data)
            setForm(storageForm(data.data))
            toast.success(data.data.enabled ? '对象存储配置已生效' : '对象存储已停用')
        } catch (error) {
            showRequestError(error, '保存对象存储配置失败')
        } finally {
            setSaving(false)
        }
    }

    const field = (key: Field, label: string, placeholder: string, required = true, type = 'text') => (
        <div className="min-w-0 space-y-2">
            <Label htmlFor={`storage-${key}`}>
                {label}
                {required && <span aria-hidden className="text-destructive">*</span>}
            </Label>
            <Input
                id={`storage-${key}`}
                type={type}
                required={required}
                autoComplete={type === 'password' ? 'new-password' : 'off'}
                spellCheck={false}
                placeholder={placeholder}
                value={form[key]}
                onChange={(event) => setForm({ ...form, [key]: event.target.value })}
            />
        </div>
    )

    return (
        <form onSubmit={save} className="space-y-5 p-4 sm:p-5">
            <header className="space-y-1.5">
                <div className="flex flex-wrap items-center gap-2">
                    <h2 className="text-sm font-semibold">对象存储</h2>
                    <span className="inline-flex items-center gap-1.5 rounded-full bg-muted px-2 py-0.5 text-xs text-muted-foreground">
                        <span className={cn('size-1.5 rounded-full', saved.enabled ? 'bg-emerald-500' : 'bg-muted-foreground/60')} />
                        {saved.enabled ? `当前使用 ${savedLabel}` : '当前未启用'}
                    </span>
                </div>
                <p className="text-xs leading-5 text-muted-foreground">用于上传头像、订单附件、打印快照和任务封面。保存后对新上传生效，已有文件不会迁移。</p>
            </header>
            {saved.loadFailed && (
                <p role="alert" className="rounded-lg border border-destructive/30 p-3 text-sm text-destructive">
                    原配置加载失败，上传已暂停。请检查配置加密密钥后重启服务，或重新填写并保存以覆盖原配置。
                </p>
            )}
            <fieldset disabled={saving} className="min-w-0 space-y-5">
                <div className="grid grid-cols-2 gap-2 xl:grid-cols-4">
                    {providers.map(({ id, label, icon: Icon }) => (
                        <button key={id} type="button" aria-pressed={selected === id}
                            onClick={() => { if (selected !== id) setForm(selectStorage(saved, id)) }}
                            className={cn(
                                'flex cursor-pointer items-center gap-1.5 rounded-lg border p-2.5 text-left text-xs transition-colors focus-visible:ring-2 focus-visible:ring-ring disabled:cursor-wait sm:gap-2 sm:p-3 sm:text-sm',
                                selected === id ? 'border-primary bg-primary/5 font-medium' : 'text-muted-foreground hover:bg-muted/60',
                            )}
                        >
                            <Icon className="hidden size-4 shrink-0 sm:block" />
                            {label}
                            {selected === id && <Check className="ml-auto size-4 shrink-0" />}
                        </button>
                    ))}
                </div>
                {form.enabled ? (
                    <>
                        <div className="space-y-4 rounded-lg border border-border/70 p-4">
                            <div className="grid gap-4 sm:grid-cols-2">
                                {field('bucket', '存储桶名称', cos ? 'images-1250000000' : 'images')}
                                {r2
                                    ? field('accountId', '账户 ID', '填写账户 ID 或下方服务端点', !form.endpoint.trim())
                                    : field('region', '区域', cos ? 'ap-shanghai' : 'us-east-1')}
                            </div>
                            {!cos && field('endpoint', '服务端点', r2 ? '留空时根据账户 ID 生成' : 'https://s3.example.com', !r2, 'url')}
                            {field('publicUrl', '文件访问地址', 'https://files.example.com', cos, 'url')}
                            <p className="text-xs leading-5 text-muted-foreground">
                                填写浏览器可访问的地址，上传后会在末尾拼接文件名。
                                {!cos && '留空时返回 /桶名/文件名，需要自行配置同源代理。'}
                            </p>
                        </div>
                        <div className="space-y-4 rounded-lg border border-border/70 p-4">
                            <div className="flex items-center gap-2 text-sm font-medium"><KeyRound className="size-4 text-muted-foreground" />访问凭据</div>
                            <div className="grid gap-4 sm:grid-cols-2">
                                {field('accessKey', cos ? 'SecretId' : 'Access Key ID', reuse ? '已保存，留空保留' : '请输入密钥 ID', requireKeys, 'password')}
                                {field('secretKey', cos ? 'SecretKey' : 'Secret Access Key', reuse ? '已保存，留空保留' : '请输入密钥', requireKeys, 'password')}
                            </div>
                            <p className="text-xs leading-5 text-muted-foreground">
                                {reuse ? '凭据已加密保存。如需更新，请同时填写两个字段。'
                                    : saved.credentialsConfigured ? '存储目标已变更，请重新填写两项凭据。保存后会替换原配置。'
                                        : '凭据将加密保存，保存后不会显示明文。'}
                            </p>
                        </div>
                    </>
                ) : (
                    <p className="rounded-lg border border-dashed bg-muted/20 p-4 text-sm leading-6 text-muted-foreground">
                        {saved.credentialsConfigured
                            ? `停用后保留 ${savedLabel} 的配置，重新选择该服务即可恢复上传。`
                            : '选择上方任一存储服务，填写存储桶信息和访问凭据即可启用。'}
                    </p>
                )}
            </fieldset>
            <div className="flex justify-end gap-2">
                <Button type="button" variant="outline" size="sm" disabled={!dirty || saving} onClick={() => setForm(original)}>撤销修改</Button>
                <Button type="submit" size="sm" disabled={!dirty || saving}>
                    {saving && <Loader2 className="size-4 animate-spin" />}
                    {saving ? '保存中…' : form.enabled ? '保存配置' : '停用存储'}
                </Button>
            </div>
        </form>
    )
}
