import { useState } from "react";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { TooltipProvider } from "@/components/ui/tooltip";
import { DiscoverTab } from "./DiscoverTab";
import { DownloadsTab } from "./DownloadsTab";
import { LibraryTab } from "./LibraryTab";
import { ServerTab } from "./ServerTab";
import { useLocalDownloads } from "./useLocalDownloads";
import { useLocalModels } from "./useLocalModels";

export type ModelsTab = "library" | "discover" | "downloads" | "server";

/**
 * The Models view: local models for this machine. App-wide, not project
 * scoped, so it is mounted by App like the Pulse dashboard and is never
 * persisted per project.
 *
 * The model list and the download jobs are owned here, not by the tabs, so a
 * job keeps updating while the user is on another tab and a completed download
 * can refresh the Library.
 */
export function ModelsView() {
  const [tab, setTab] = useState<ModelsTab>("library");
  const models = useLocalModels();
  const downloads = useLocalDownloads({ onCompleted: models.refresh });

  return (
    <TooltipProvider delayDuration={200}>
      <div className="flex-1 min-w-0 overflow-auto p-4" data-testid="models-view">
        <div className="mb-4">
          <h2 className="text-lg font-semibold">Models</h2>
          <p className="text-sm text-muted-foreground">
            Language models that run on this machine. They are not tied to a project.
          </p>
        </div>
        <Tabs value={tab} onValueChange={(v) => setTab(v as ModelsTab)}>
          <TabsList>
            <TabsTrigger value="library">Library</TabsTrigger>
            <TabsTrigger value="discover">Discover</TabsTrigger>
            <TabsTrigger value="downloads">Downloads</TabsTrigger>
            <TabsTrigger value="server">Server</TabsTrigger>
          </TabsList>
          <TabsContent value="library" className="mt-4">
            <LibraryTab store={models} onGoToDiscover={() => setTab("discover")} />
          </TabsContent>
          <TabsContent value="discover" className="mt-4">
            <DiscoverTab downloads={downloads} />
          </TabsContent>
          <TabsContent value="downloads" className="mt-4">
            <DownloadsTab store={downloads} onGoToLibrary={() => setTab("library")} />
          </TabsContent>
          <TabsContent value="server" className="mt-4">
            <ServerTab models={models} />
          </TabsContent>
        </Tabs>
      </div>
    </TooltipProvider>
  );
}
