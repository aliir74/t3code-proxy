import { useEffect, useId, useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { useNavigate } from 'react-router-dom';
import { IconSearch } from '@/components/ui/icons';
import type { NavGroup } from './navigation';
import styles from './PageFinder.module.scss';

interface Props {
  groups: NavGroup[];
  collapsed: boolean;
  mac: boolean;
  onNavigate?: () => void;
}

export function PageFinder({ groups, collapsed, mac, onNavigate }: Props) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const dialog = useRef<HTMLDialogElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState('');
  const [index, setIndex] = useState(0);
  const listId = useId();
  const words = query.trim().toLowerCase().split(/\s+/);
  // A page's name beats a match in its path or hidden details: "log" is Logs before Accounts.
  const named = (label: string) => words.every((word) => label.toLowerCase().includes(word));
  const pages = groups
    .flatMap((group) =>
      group.items.flatMap((item) => (item.kind === 'drawer' ? item.children : [item]))
    )
    .filter((page) => {
      const text = [page.label, page.path, page.meta].join(' ').toLowerCase();
      return words.every((word) => text.includes(word));
    })
    .sort((a, b) => Number(named(b.label)) - Number(named(a.label)));
  const current = Math.max(0, Math.min(index, pages.length - 1));
  const open = () => {
    dialog.current?.showModal();
    search.current?.focus();
  };
  useEffect(() => {
    const shortcut = (event: KeyboardEvent) => {
      if (
        event.defaultPrevented ||
        !(event.ctrlKey || event.metaKey) ||
        event.altKey ||
        event.shiftKey ||
        event.key.toLowerCase() !== 'k' ||
        document.querySelector('dialog[open], [role="dialog"]:not(.app-sidebar)')
      )
        return;
      event.preventDefault();
      open();
    };
    window.addEventListener('keydown', shortcut);
    return () => window.removeEventListener('keydown', shortcut);
  }, []);
  const choose = (path: string) => {
    dialog.current?.close();
    onNavigate?.();
    navigate(path);
  };
  return (
    <>
      <button
        type="button"
        className={styles.trigger}
        aria-label={t('sidebar.find_page')}
        aria-keyshortcuts="Meta+K Control+K"
        onClick={open}
        title={t('sidebar.find_page')}
      >
        <IconSearch size={16} />
        {!collapsed && (
          <>
            <span>{t('sidebar.find_page')}</span>
            <kbd>{t('sidebar.find_shortcut', { modifier: mac ? '⌘' : 'Ctrl' })}</kbd>
          </>
        )}
      </button>
      <dialog
        ref={dialog}
        className={styles.dialog}
        aria-label={t('sidebar.find_page')}
        onClose={() => {
          setQuery('');
          setIndex(0);
        }}
        onClick={(event) => {
          if (event.target === event.currentTarget) dialog.current?.close();
        }}
      >
        <div className={styles.search}>
          <IconSearch size={18} />
          <input
            ref={search}
            value={query}
            role="combobox"
            aria-label={t('sidebar.find_page')}
            aria-expanded="true"
            aria-controls={listId}
            aria-autocomplete="list"
            aria-activedescendant={pages.length ? listId + '-' + current : undefined}
            placeholder={t('sidebar.find_hint')}
            onChange={(event) => {
              setQuery(event.target.value);
              setIndex(0);
            }}
            onKeyDown={(event) => {
              if (event.nativeEvent.isComposing || !pages.length) return;
              if (event.key === 'Enter') {
                event.preventDefault();
                choose(pages[current].path);
              } else if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
                event.preventDefault();
                const next =
                  (current + (event.key === 'ArrowDown' ? 1 : -1) + pages.length) % pages.length;
                setIndex(next);
                document.getElementById(listId + '-' + next)?.scrollIntoView({ block: 'nearest' });
              }
            }}
          />
        </div>
        <div
          className={styles.results}
          id={listId}
          role="listbox"
          aria-label={t('sidebar.navigation_label')}
        >
          {pages.map((page, i) => (
            <button
              type="button"
              role="option"
              aria-selected={i === current}
              key={page.path}
              tabIndex={-1}
              id={listId + '-' + i}
              onClick={() => choose(page.path)}
            >
              {page.icon}
              <span>{page.label}</span>
              <small>{page.path}</small>
            </button>
          ))}
        </div>
        {!pages.length && (
          <p className={styles.empty} role="status">
            {t('sidebar.no_pages')}
          </p>
        )}
      </dialog>
    </>
  );
}
