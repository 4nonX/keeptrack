import { useQueryClient } from '@tanstack/react-query'
import { Plus } from 'lucide-react'
import { NavLink, Navigate, Route, Routes } from 'react-router'

import { messageOf } from './api'
import { LookProvider } from './components/look-provider'
import { Button, buttonClass } from './components/ui/button'
import { useLiveUpdates, usePages, useStatus } from './hooks'
import { t } from './language'
import { entryOf, usualPages } from './menu'
import { AddPage } from './pages/add-page'
import { ConnectBrowserPage } from './pages/connect-browser-page'
import { ConnectionsPage, ConnectReturnPage } from './pages/connections-page'
import { CustomizePage } from './pages/customize-page'
import { HomePage } from './pages/home-page'
import { ImportPage } from './pages/import-page'
import { ItemPage } from './pages/item-page'
import { LibraryPage } from './pages/library-page'
import { OwnPage } from './pages/own-page'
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
        <Button onClick={() => void status.refetch()}>{t('Try again')}</Button>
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
  const pages = usePages()
  if (pages.isPending) return null
  return (
    <>
      <nav className="nav" aria-label={t('Main')}>
        <NavLink to="/" className="brand" end>
          <img src="/icon.svg" alt="" width="32" height="32" />
          <span>KeepTrack</span>
        </NavLink>
        {(pages.data ?? usualPages).map((page) => {
          const { name, to, icon: Icon } = entryOf(page)
          return (
            <NavLink key={page.id} to={to} end={to === '/'} className={buttonClass('quiet')}>
              <Icon aria-hidden /> <span className="nav-name">{name}</span>
            </NavLink>
          )
        })}
        <NavLink to="/add" className={buttonClass('main', 'nav-add')}>
          <Plus aria-hidden /> {t('Add')}
        </NavLink>
      </nav>
      <main className="page">
        <Routes>
          <Route path="/" element={<HomePage />} />
          <Route path="/library" element={<LibraryPage />} />
          <Route path="/page/:id" element={<OwnPage />} />
          <Route path="/sites" element={<SitesPage />} />
          <Route path="/item/:id" element={<ItemPage />} />
          <Route path="/add" element={<AddPage />} />
          <Route path="/import" element={<ImportPage />} />
          <Route path="/connections" element={<ConnectionsPage />} />
          <Route path="/connect/myanimelist" element={<ConnectReturnPage />} />
          <Route path="/connect/browser" element={<ConnectBrowserPage status={status} />} />
          <Route path="/customize" element={<CustomizePage />} />
          <Route path="/settings" element={<SettingsPage status={status} />} />
          <Route path="*" element={<Navigate to="/" replace />} />
        </Routes>
      </main>
      <footer className="running-version">KeepTrack {status.version}</footer>
    </>
  )
}
