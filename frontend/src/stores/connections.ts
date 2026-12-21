import { defineStore } from "pinia";
import { computed, ref, watch } from "vue";
import { Events } from "@wailsio/runtime";
import { errorMessage, isCanceled } from "@/lib/errors";
import { readJson, writeJson } from "@/lib/persist";
import {
  ConnectionsService,
  DriversService,
  WindowsService,
  type DriverInfo,
  type Field,
  type Profile,
  type SaveProfileInput,
} from "@/lib/wails";
import { invalidateCatalog } from "@/features/editor/sql/catalogCache";
import { useExplorerStore } from "@/stores/explorer";
import { useQueryStore } from "@/stores/query";

const SELECTED_KEY = "lotustab.selectedId";


export const useConnectionsStore = defineStore("connections", () => {
  const profiles = ref<Profile[]>([]);
  const drivers = ref<DriverInfo[]>([]);
  const connectedIds = ref<string[]>([]);
  const pinnedIds = ref<string[]>([]);
  const recentIds = ref<string[]>([]);
  const storedSelected = readJson<unknown>(SELECTED_KEY, "");
  const selectedId = ref(typeof storedSelected === "string" ? storedSelected : "");
  const connectingIds = ref<string[]>([]);
  /** Why opening a connection failed, by profile id. The workspace shows it. */
  const connectErrors = ref<Record<string, string>>({});
  const pendingConnect = new Map<string, { cancel: () => void; promise: Promise<void> }>();
  const loading = ref(false);
  const error = ref("");

  watch(selectedId, (id) => writeJson(SELECTED_KEY, id));

  const selected = computed(() => profiles.value.find((p) => p.id === selectedId.value));

  const pinnedProfiles = computed(() =>
    pinnedIds.value
      .map((id) => profiles.value.find((p) => p.id === id))
      .filter((p): p is Profile => Boolean(p)),
  );

  const recentProfiles = computed(() =>
    recentIds.value
      .map((id) => profiles.value.find((p) => p.id === id))
      .filter((p): p is Profile => Boolean(p)),
  );

  function isConnected(id: string) {
    return connectedIds.value.includes(id);
  }

  function isConnecting(id: string) {
    return connectingIds.value.includes(id);
  }

  function isPinned(id: string) {
    return pinnedIds.value.includes(id);
  }

  function driverById(id: string) {
    return drivers.value.find((d) => d.id === id);
  }

  /** Import needs a live connection whose driver accepts SQL scripts. */
  function canImport(id: string) {
    if (!isConnected(id)) {
      return false;
    }
    const profile = profiles.value.find((p) => p.id === id);
    return Boolean(profile && driverById(profile.driverId)?.importFormats?.includes("sql"));
  }

  function profileById(id: string) {
    return profiles.value.find((p) => p.id === id);
  }

  function specFor(driverId: string): Field[] {
    return driverById(driverId)?.connectionSpec ?? [];
  }

  function applyState(state: {
    profiles?: Profile[] | null;
    pinnedIds?: string[] | null;
    recentIds?: string[] | null;
  }) {
    profiles.value = state.profiles ?? [];
    pinnedIds.value = state.pinnedIds ?? [];
    recentIds.value = state.recentIds ?? [];
    if (selectedId.value && !profiles.value.some((p) => p.id === selectedId.value)) {
      selectedId.value = "";
    }
  }

  function setConnectedIds(next: string[] | null | undefined) {
    const ids = next ?? [];
    const prev = connectedIds.value;
    connectedIds.value = ids;
    for (const id of ids) {
      delete connectErrors.value[id];
    }
    const still = new Set(ids);
    for (const id of prev) {
      if (!still.has(id)) {
        useQueryStore().dropTableData(id);
        invalidateCatalog(id);
      }
    }
  }

  async function refresh() {
    loading.value = true;
    error.value = "";
    try {
      const [state, nextDrivers, nextConnected] = await Promise.all([
        ConnectionsService.List(),
        DriversService.List(),
        ConnectionsService.ConnectedIDs(),
      ]);
      applyState(state);
      drivers.value = nextDrivers ?? [];
      setConnectedIds(nextConnected);
    } catch (err) {
      error.value = errorMessage(err);
      throw err;
    } finally {
      loading.value = false;
    }
  }

  async function refreshConnected() {
    setConnectedIds(await ConnectionsService.ConnectedIDs());
  }

  async function refreshNav() {
    applyState(await ConnectionsService.List());
  }

  async function syncFromBackend() {
    try {
      const [state, nextConnected] = await Promise.all([
        ConnectionsService.List(),
        ConnectionsService.ConnectedIDs(),
      ]);
      applyState(state);
      setConnectedIds(nextConnected);
    } catch {
      // Keep the current window usable if a sync tick fails.
    }
  }

  Events.On("connections:changed", () => {
    void syncFromBackend();
  });

  async function save(input: SaveProfileInput) {
    const saved = await ConnectionsService.Save({
      ...input,
      params: input.params ?? {},
    });
    await refresh();
    return saved;
  }

  async function test(input: SaveProfileInput) {
    await ConnectionsService.Test({
      ...input,
      params: input.params ?? {},
    });
  }

  async function fetchDatabases(input: SaveProfileInput) {
    return (
      (await ConnectionsService.FetchDatabases({
        ...input,
        params: input.params ?? {},
      })) ?? []
    );
  }

  async function remove(id: string) {
    await ConnectionsService.Delete(id);
    useQueryStore().removeForProfile(id);
    useExplorerStore().removeProfile(id);
    await refresh();
  }

  async function clone(id: string) {
    const profile = await ConnectionsService.Clone(id);
    await refresh();
    return profile;
  }

  async function connect(id: string) {
    if (connectedIds.value.includes(id)) {
      return;
    }
    const pending = pendingConnect.get(id);
    if (pending) {
      return pending.promise;
    }
    connectingIds.value = [...connectingIds.value, id];
    delete connectErrors.value[id];
    const call = ConnectionsService.Connect(id);
    const work = (async () => {
      try {
        await call;
        await refresh();
      } catch (err) {
        if (isCanceled(err)) {
          return;
        }
        throw err;
      } finally {
        connectingIds.value = connectingIds.value.filter((item) => item !== id);
        pendingConnect.delete(id);
      }
    })();
    pendingConnect.set(id, { cancel: () => call.cancel(), promise: work });
    return work;
  }

  function cancelConnect(id: string) {
    pendingConnect.get(id)?.cancel();
  }

  async function disconnect(id: string) {
    await ConnectionsService.Disconnect(id);
    await refreshConnected();
  }

  function select(id: string) {
    selectedId.value = id;
    void touchRecent(id);
  }

  async function openInNewWindow(profile: Profile) {
    const queries = useQueryStore();
    const snap = queries.snapshotForProfile(profile.id);
    await WindowsService.OpenConnection(
      profile.id,
      profile.name,
      snap.tabs.length > 0 ? JSON.stringify(snap) : "",
    );
    queries.removeForProfile(profile.id);
    if (selectedId.value === profile.id) {
      selectedId.value = "";
    }
  }

  async function setPinned(id: string, pinned: boolean) {
    await ConnectionsService.SetPinned(id, pinned);
    await refreshNav();
  }

  async function togglePinned(id: string) {
    await setPinned(id, !isPinned(id));
  }

  async function reorderPinned(ids: string[]) {
    const prev = pinnedIds.value;
    pinnedIds.value = ids;
    try {
      await ConnectionsService.ReorderPinned(ids);
    } catch (err) {
      pinnedIds.value = prev;
      throw err;
    }
  }

  async function reorderProfiles(ids: string[]) {
    const prev = profiles.value;
    const byId = new Map(profiles.value.map((p) => [p.id, p]));
    profiles.value = ids.map((id) => byId.get(id)).filter((p): p is Profile => Boolean(p));
    try {
      await ConnectionsService.ReorderProfiles(ids);
    } catch (err) {
      profiles.value = prev;
      throw err;
    }
  }

  async function setColor(id: string, color: string) {
    await ConnectionsService.SetColor(id, color);
    await refreshNav();
  }

  async function touchRecent(id: string) {
    if (!id) {
      return;
    }
    try {
      await ConnectionsService.TouchRecent(id);
      await refreshNav();
    } catch {
      // Selection still works if prefs fail to persist.
    }
  }

  return {
    profiles,
    drivers,
    connectedIds,
    pinnedIds,
    recentIds,
    selectedId,
    connectingIds,
    connectErrors,
    loading,
    error,
    selected,
    pinnedProfiles,
    recentProfiles,
    isConnected,
    isConnecting,
    isPinned,
    driverById,
    canImport,
    profileById,
    specFor,
    refresh,
    save,
    test,
    fetchDatabases,
    remove,
    clone,
    connect,
    cancelConnect,
    disconnect,
    select,
    openInNewWindow,
    setPinned,
    togglePinned,
    reorderPinned,
    reorderProfiles,
    setColor,
    touchRecent,
  };
});
