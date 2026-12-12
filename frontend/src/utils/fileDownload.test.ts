import { describe, expect, it } from 'vitest'
import { filenameFromContentDisposition, readBlobErrorMessage } from '@/utils/fileDownload'

describe('file download helpers', () => {
  it('reads plain and encoded filenames from Content-Disposition', () => {
    expect(filenameFromContentDisposition('attachment; filename="mars-printer-hub-20260101-120000.db"', 'x.db'))
      .toBe('mars-printer-hub-20260101-120000.db')
    expect(filenameFromContentDisposition("attachment; filename*=UTF-8''%E5%A4%87%E4%BB%BD.db", 'x.db'))
      .toBe('备份.db')
  })

  it('falls back when the header is missing or unsafe', () => {
    expect(filenameFromContentDisposition(undefined, 'backup.db')).toBe('backup.db')
    expect(filenameFromContentDisposition('attachment', 'backup.db')).toBe('backup.db')
    expect(filenameFromContentDisposition('attachment; filename="../../etc/passwd"', 'backup.db')).toBe('passwd')
    expect(filenameFromContentDisposition("attachment; filename*=UTF-8''%E0%A4", 'backup.db')).toBe('backup.db')
  })

  it('extracts business errors returned as JSON blobs', async () => {
    const error = new Blob([JSON.stringify({ code: 42900, message: '已有备份正在生成，请稍后再试' })],
      { type: 'application/json' })
    await expect(readBlobErrorMessage(error)).resolves.toBe('已有备份正在生成，请稍后再试')

    const file = new Blob(['SQLite format 3\u0000'], { type: 'application/octet-stream' })
    await expect(readBlobErrorMessage(file)).resolves.toBeUndefined()
  })
})
