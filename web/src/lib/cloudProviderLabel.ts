/** Display names for cloud providers. Shared by the Files tree and Settings. */
export const PROVIDER_LABELS: Record<string, string> = {
  dropbox: "Dropbox",
  "google-drive": "Google Drive",
  onedrive: "OneDrive",
  gcs: "Google Cloud Storage",
  s3: "S3",
};

export function providerLabel(provider: string): string {
  return (
    PROVIDER_LABELS[provider] ??
    provider.replace(/-/g, " ").replace(/\b\w/g, (c) => c.toUpperCase())
  );
}
