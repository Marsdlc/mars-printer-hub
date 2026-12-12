/** 从 Content-Disposition 中取文件名，只保留安全的文件名字符。 */
export function filenameFromContentDisposition(header: unknown, fallback: string): string {
    if (typeof header !== 'string') return fallback
    const encoded = /filename\*=UTF-8''([^;]+)/i.exec(header)?.[1]
    let name = encoded ? safeDecode(encoded) : /filename="?([^";]+)"?/i.exec(header)?.[1]
    name = name?.split(/[\\/]/).pop()?.trim()
    return name || fallback
}

function safeDecode(value: string): string | undefined {
    try {
        return decodeURIComponent(value)
    } catch {
        return undefined
    }
}

/** 以 blob 方式请求文件时，后端的业务错误仍是 JSON，读出其中的提示。 */
export async function readBlobErrorMessage(blob: Blob): Promise<string | undefined> {
    if (!blob.type.includes('json')) return undefined
    try {
        const payload = JSON.parse(await blob.text()) as { code?: number; message?: unknown }
        if (payload.code !== undefined && payload.code !== 0) {
            return typeof payload.message === 'string' && payload.message ? payload.message : '下载失败'
        }
    } catch {
        return '下载失败'
    }
    return undefined
}

/** 让浏览器保存 blob。 */
export function saveBlob(blob: Blob, filename: string) {
    const url = URL.createObjectURL(blob)
    const link = document.createElement('a')
    link.href = url
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
    setTimeout(() => URL.revokeObjectURL(url), 0)
}
