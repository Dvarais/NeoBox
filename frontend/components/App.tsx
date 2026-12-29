import type { JSX } from 'preact';
import { useEffect } from 'preact/hooks';
import { Sidebar } from './Sidebar';
import { TitleBar } from './TitleBar';
import { HomeView } from './HomeView';
import { ServersView } from './ServersView';
import { HistoryView } from './HistoryView';
import { RoutesView } from './RoutesView';
import { ConnectionsView } from './ConnectionsView';
import { SettingsView } from './SettingsView';
import { LogsView } from './LogsView';
import { Modals } from './Modals';
import { initApp } from '../modules/settings-controller';

export function App(): JSX.Element {
  useEffect(() => {
    void initApp();
  }, []);

  return (
    <>
      <Sidebar />
      <main id="main">
        <TitleBar />
        <HomeView />
        <ServersView />
        <HistoryView />
        <RoutesView />
        <ConnectionsView />
        <SettingsView />
        <LogsView />
      </main>
      <Modals />
    </>
  );
}
