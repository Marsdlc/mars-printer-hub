// 打印机型号示意图（开灯 / 关灯）
import a1On from '@/assets/images/printer/a1/on_a1.webp'
import a1Off from '@/assets/images/printer/a1/off_a1.webp'
import a1miniOn from '@/assets/images/printer/a1mini/on_a1mini.webp'
import a1miniOff from '@/assets/images/printer/a1mini/off_a1mini.webp'
import a2lOn from '@/assets/images/printer/a2l/on_a2l.webp'
import a2lOff from '@/assets/images/printer/a2l/off_a2l.webp'
import x1cOn from '@/assets/images/printer/x1c/on_x1c.webp'
import x1cOff from '@/assets/images/printer/x1c/off_x1c.webp'
import x2dOn from '@/assets/images/printer/x2d/on_x2d.webp'
import x2dOff from '@/assets/images/printer/x2d/off_x2d.webp'
import p1sOn from '@/assets/images/printer/p1s/on_p1s.webp'
import p1sOff from '@/assets/images/printer/p1s/off_p1s.webp'
import p2sOn from '@/assets/images/printer/p2s/on_p2s.webp'
import p2sOff from '@/assets/images/printer/p2s/off_p2s.webp'
import p3cOn from '@/assets/images/printer/p3c/on_p3c.webp'
import p3cOff from '@/assets/images/printer/p3c/off_p3c.webp'
import h2dOn from '@/assets/images/printer/h2d/on_h2d.webp'
import h2dOff from '@/assets/images/printer/h2d/off_h2d.webp'
import h2sOn from '@/assets/images/printer/h2s/on_h2s.webp'
import h2sOff from '@/assets/images/printer/h2s/off_h2s.webp'
import h2cOn from '@/assets/images/printer/h2c/on_h2c.webp'
import h2cOff from '@/assets/images/printer/h2c/off_h2c.webp'
import h3cOn from '@/assets/images/printer/h3c/on_h3c.webp'
import h3cOff from '@/assets/images/printer/h3c/off_h3c.webp'

export const printerImages: Record<string, { on: string, off: string }> = {
    A1: { on: a1On, off: a1Off },
    A1MINI: { on: a1miniOn, off: a1miniOff },
    A2L: { on: a2lOn, off: a2lOff },
    X1C: { on: x1cOn, off: x1cOff },
    X2D: { on: x2dOn, off: x2dOff },
    P1S: { on: p1sOn, off: p1sOff },
    P2S: { on: p2sOn, off: p2sOff },
    P3C: { on: p3cOn, off: p3cOff },
    H2D: { on: h2dOn, off: h2dOff },
    H2S: { on: h2sOn, off: h2sOff },
    H2C: { on: h2cOn, off: h2cOff },
    H3C: { on: h3cOn, off: h3cOff },
}

/** 按型号取示意图，未知型号回退到 P1S */
export const getPrinterImage = (model?: string, lightOn = false) => {
    const images = (model && printerImages[model.toUpperCase()]) || printerImages.P1S
    return lightOn ? images.on : images.off
}
