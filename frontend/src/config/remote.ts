export const DEFAULT_CONFIG_URLS = {
    colorUrl: '/color.json',
    filamentsUrl: '/filaments.json',
    spoolUrl: '/spoolConfig.json',
}

export type ConfigUrls = typeof DEFAULT_CONFIG_URLS

export function resolveConfigUrls(data?: Partial<ConfigUrls> | null): ConfigUrls {
    return {
        colorUrl: data?.colorUrl?.trim() || DEFAULT_CONFIG_URLS.colorUrl,
        filamentsUrl: data?.filamentsUrl?.trim() || DEFAULT_CONFIG_URLS.filamentsUrl,
        spoolUrl: data?.spoolUrl?.trim() || DEFAULT_CONFIG_URLS.spoolUrl,
    }
}
