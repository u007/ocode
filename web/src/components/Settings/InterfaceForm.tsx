import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Switch } from "@/components/ui/switch";
import {
  applySimpleModeProfile,
  deleteSimpleModeProfile,
  resetSimpleModeLayout,
  saveSimpleModeProfile,
  setSimpleModeCenterChat,
  setSimpleModeEnabled,
  setSimpleModeShow,
  useSimpleMode,
  type SimpleModeShowKey,
} from "@/lib/simpleMode";

const SHOW_OPTIONS: Array<{ key: SimpleModeShowKey; label: string; description?: string }> = [
  { key: "sidebar", label: "Project sidebar", description: "Projects and sessions on the left." },
  { key: "coworkPanel", label: "Cowork panel", description: "Context, tasks and tools on the right." },
  { key: "sessionTabs", label: "Session tab bar", description: "Pills for open sessions and terminals." },
  { key: "subTabs", label: "Chat sub-tabs", description: "Chat, Status and Changes inside a session." },
  { key: "statusBar", label: "Status bar", description: "Model, tokens and status along the bottom." },
  { key: "headerButtons", label: "Header buttons", description: "Pulse, Models and the profile switcher." },
  { key: "files", label: "Files tab" },
  { key: "git", label: "Git tab" },
  { key: "cron", label: "Cron tab" },
  { key: "assets", label: "Assets tab" },
  { key: "db", label: "DB tab" },
  { key: "artifacts", label: "Artifacts tab" },
  { key: "advancedSettings", label: "Advanced settings", description: "Keep every section in the Settings menu." },
];

function Row({
  label,
  description,
  checked,
  onChange,
}: {
  label: string;
  description?: string;
  checked: boolean;
  onChange: (value: boolean) => void;
}) {
  return (
    <div className="flex items-center justify-between gap-4 py-1.5">
      <div className="min-w-0">
        <div className="text-sm text-foreground">{label}</div>
        {description && <div className="text-xs text-muted-foreground">{description}</div>}
      </div>
      <Switch checked={checked} onCheckedChange={onChange} aria-label={label} />
    </div>
  );
}

export default function InterfaceForm() {
  const config = useSimpleMode();
  const [profileName, setProfileName] = useState("");
  const [saveError, setSaveError] = useState<string | null>(null);
  const profileNames = Object.keys(config.profiles).sort((a, b) => a.localeCompare(b));

  const save = () => {
    if (saveSimpleModeProfile(profileName)) {
      setProfileName("");
      setSaveError(null);
    } else {
      setSaveError(profileName.trim() ? "Too many saved profiles. Delete one first." : "Enter a name first.");
    }
  };

  return (
    <div className="max-w-xl space-y-6 p-6">
      <div>
        <h2 className="text-sm font-semibold text-foreground">Interface</h2>
        <p className="mt-1 text-xs text-muted-foreground">
          Simple mode gives a cleaner layout like the Claude desktop app. Choose what stays visible. Settings is always
          reachable.
        </p>
      </div>

      <Row
        label="Simple mode"
        description="Hide the extra panels, tabs and settings that are switched off below."
        checked={config.enabled}
        onChange={setSimpleModeEnabled}
      />

      <section aria-label="What to show" className="space-y-1">
        <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">What to show</h3>
        <Row
          label="Centered chat column"
          description="Keep messages and the composer in one readable column."
          checked={config.centerChat}
          onChange={setSimpleModeCenterChat}
        />
        {SHOW_OPTIONS.map((opt) => (
          <Row
            key={opt.key}
            label={opt.label}
            description={opt.description}
            checked={config.show[opt.key]}
            onChange={(v) => setSimpleModeShow(opt.key, v)}
          />
        ))}
        <div className="pt-2">
          <Button type="button" variant="outline" size="sm" onClick={resetSimpleModeLayout}>
            Reset to simple defaults
          </Button>
        </div>
      </section>

      <section aria-label="Saved profiles" className="space-y-2">
        <h3 className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">Saved profiles</h3>
        <p className="text-xs text-muted-foreground">
          Save the choices above under a name, then apply them in one click.
          {config.activeProfile && (
            <>
              {" "}Current: <span className="font-medium text-foreground">{config.activeProfile}</span>.
            </>
          )}
        </p>
        <form
          className="flex gap-2"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
        >
          <Input
            value={profileName}
            onChange={(e) => setProfileName(e.target.value)}
            placeholder="Profile name"
            aria-label="Profile name"
            maxLength={60}
            className="h-8 text-xs"
          />
          <Button type="submit" size="sm" disabled={!profileName.trim()}>
            Save current
          </Button>
        </form>
        {saveError && <div className="text-xs text-red-400">{saveError}</div>}
        {profileNames.length === 0 ? (
          <div className="text-xs text-muted-foreground">No saved profiles yet.</div>
        ) : (
          <ul className="divide-y divide-border rounded-md border border-border">
            {profileNames.map((name) => (
              <li key={name} className="flex items-center justify-between gap-2 px-3 py-2">
                <span className="min-w-0 truncate text-sm">
                  {name}
                  {config.activeProfile === name && (
                    <span className="ml-2 text-[10px] uppercase tracking-wide text-emerald-400">active</span>
                  )}
                </span>
                <span className="flex shrink-0 gap-1">
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    onClick={() => applySimpleModeProfile(name)}
                    aria-label={`Apply profile ${name}`}
                  >
                    Apply
                  </Button>
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    onClick={() => deleteSimpleModeProfile(name)}
                    aria-label={`Delete profile ${name}`}
                  >
                    Delete
                  </Button>
                </span>
              </li>
            ))}
          </ul>
        )}
      </section>
    </div>
  );
}
