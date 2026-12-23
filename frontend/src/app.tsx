import { useQueryClient } from '@tanstack/react-query'
import { Globe, Import, LibraryBig, Play, Plus, Settings } from 'lucide-react'
import { NavLink, Navigate, Route, Routes } from 'react-router'

import { messageOf } from './api'
import { LookProvider } from './components/look-provider'
import { useLiveUpdates, useStatus } from './hooks'
import { AddPage } from './pages/add-page'
import { ConnectionsPage, ConnectReturnPage } from './pages/connections-page'
import { CustomizePage } from './pages/customize-page'
import { HomePage } from './pages/home-page'
import { ImportPage } from './pages/import-page'
import { ItemPage } from './pages/item-page'
import { LibraryPage } from './pages/library-page'
import { SettingsPage } from './pages/settings-page'
import { SignInPage } from './pages/sign-in-page'
import { SitesPage } from './pages/sites-page'
import type { ServerStatus } from './types'

export function App() {
  const status = useStatus()
  const client = useQueryClient()
  if (status.isPending) return null
  if (status.isError)
    return (
      <main className="sign-in">
        <p className="problem">{messageOf(status.error)}</p>
        <button type="button" className="button" onClick={() => void status.refetch()}>
          Try again
        </button>
      </main>
    )
  if (!status.data.signed_in) return <SignInPage setup={status.data.setup_required} onDone={() => void client.resetQueries()} />
  return (
    <LookProvider>
      <SignedIn status={status.data} />
    </LookProvider>
  )
}

function SignedIn({ status }: { status: ServerStatus }) {
  useLiveUpdates()
  return (
    <>
      <nav className="nav" aria-label="Main">
        <NavLink to="/" className="brand" end>
          <img src="/icon.svg" alt="" width="32" height="32" />
          <span>KeepTrack</span>
        </NavLink>
        <NavLink to="/" end>
          <Play aria-hidden /> Watch
        </NavLink>
        <NavLink to="/library">
          <LibraryBig aria-hidden /> Library
        </NavLink>
        <NavLink to="/sites">
          <Globe aria-hidden /> Sites
        </NavLink>
        <NavLink to="/import">
          <Import aria-hidden /> Import
        </NavLink>
        <NavLink to="/settings">
          <Settings aria-hidden /> Settings
        </NavLink>
        <NavLink to="/add" className="nav-add">
          <Plus aria-hidden /> Add
        </NavLink>
      </nav>
      <main className="page">
        <Routes>
          <Route path="/" element={<HomePage />} />
          <Route path="/library" element={<LibraryPage />} />
          <Route path="/sites" element={<SitesPage />} />
          <Route path="/item/:id" element={<ItemPage />} />
          <Route path="/add" element={<AddPage />} />
          <Route path="/import" element={<ImportPage />} />
          <Route path="/connections" element={<ConnectionsPage />} />
          <Route path="/connect/myanimelist" element={<ConnectReturnPage />} />
          <Route path="/customize" element={<CustomizePage />} />
          <Route path="/settings" element={<SettingsPage status={status} />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </main>
    </>
  )
}
