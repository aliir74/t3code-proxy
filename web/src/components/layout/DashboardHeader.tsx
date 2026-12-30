import type { Ref } from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import { useTranslation } from 'react-i18next';
import { BRAND_LOGO_URI, BRAND_NAME } from '@/assets/brandLogo';
import { IconMenu } from '@/components/ui/icons';
import { useConnectionStatus } from '@/hooks/useConnectionStatus';
import { useAuthStore } from '@/stores';
import type { NavGroup } from './navigation';
import { PageFinder } from './PageFinder';
import { isMac } from '@/utils/sidebarShortcut';
import { SIDEBAR_ID } from './Sidebar';

interface Props {
  groups: NavGroup[];
  menuRef: Ref<HTMLButtonElement>;
  drawerOpen: boolean;
  onOpenDrawer: () => void;
}

const paths = ['/quota', '/dashboard', '/clients', '/routing', '/logs', '/config'];

export function DashboardHeader({ groups, menuRef, drawerOpen, onOpenDrawer }: Props) {
  const { t } = useTranslation();
  const { pathname } = useLocation();
  const status = useConnectionStatus();
  const apiBase = useAuthStore((s) => s.apiBase);
  let address = '';
  try {
    address = new URL(apiBase).host;
  } catch {
    // The store can be empty during disconnection.
  }
  const links = groups.flatMap((group) => group.items).filter((item) => item.kind === 'link');
  return (
    <header className="dashboard-top">
      <div>
        <button
          className="dashboard-menu"
          type="button"
          ref={menuRef}
          onClick={onOpenDrawer}
          aria-controls={drawerOpen ? SIDEBAR_ID : undefined}
          aria-haspopup="dialog"
          aria-expanded={drawerOpen}
          aria-label={t('sidebar.open_menu')}
        >
          <img src={BRAND_LOGO_URI} width={31} height={31} alt="" />
          <strong>{BRAND_NAME}</strong>
          <IconMenu size={16} />
        </button>
        <nav aria-label={t('sidebar.label')}>
          {paths.map((path) => {
            const item = links.find((link) => link.path === path);
            if (!item) return null;
            return (
              <NavLink key={path} to={path === '/quota' && pathname === '/' ? '/' : path} end>
                {item.icon}
                {item.label}
              </NavLink>
            );
          })}
        </nav>
        <span className="dashboard-hub" role="status" title={address} data-state={status}>
          <span className="sr-only">{t(`common.${status}_status`)}</span>
          <b>{address}</b>
        </span>
        {!drawerOpen && <PageFinder groups={groups} collapsed={false} mac={isMac()} />}
      </div>
    </header>
  );
}
