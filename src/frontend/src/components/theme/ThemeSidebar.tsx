import React, { useRef, useState } from 'react';
import {
  Archive,
  ArchiveRestore,
  FolderPlus,
  Loader2,
  PanelLeftClose,
  PanelLeftOpen,
  Pencil,
  Trash2,
  Upload,
} from 'lucide-react';
import { usePreserveScroll } from '../../hooks/usePreserveScroll';
import { useSidebarCollapsed } from '../../hooks/useSidebarCollapsed';
import type { Theme, ThemeMarketType } from '../../types/screener';

interface ThemeSidebarProps {
  isActive?: boolean;
  market: ThemeMarketType;
  onMarketChange: (market: ThemeMarketType) => void;
  includeArchived: boolean;
  onIncludeArchivedChange: (include: boolean) => void;
  themes: Theme[];
  selectedThemeId: number | null;
  loadingThemes: boolean;
  onSelectTheme: (themeId: number) => void;
  onCreateTheme: (name: string, description: string) => Promise<boolean>;
  onSaveThemeEdit: (themeId: number, name: string, description: string) => Promise<boolean>;
  onToggleArchive: (theme: Theme) => Promise<void>;
  onDeleteTheme: (themeId: number) => Promise<void>;
  onOpenImport: () => void;
}

export const ThemeSidebar: React.FC<ThemeSidebarProps> = ({
  isActive = true,
  market,
  onMarketChange,
  includeArchived,
  onIncludeArchivedChange,
  themes,
  selectedThemeId,
  loadingThemes,
  onSelectTheme,
  onCreateTheme,
  onSaveThemeEdit,
  onToggleArchive,
  onDeleteTheme,
  onOpenImport,
}) => {
  const [collapsed, setCollapsed] = useSidebarCollapsed();
  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newThemeName, setNewThemeName] = useState('');
  const [newThemeDesc, setNewThemeDesc] = useState('');
  const [creatingTheme, setCreatingTheme] = useState(false);

  const [editingThemeId, setEditingThemeId] = useState<number | null>(null);
  const [editThemeName, setEditThemeName] = useState('');
  const [editThemeDesc, setEditThemeDesc] = useState('');
  const [confirmDeleteThemeId, setConfirmDeleteThemeId] = useState<number | null>(null);
  const listRef = useRef<HTMLDivElement>(null);
  usePreserveScroll(listRef, isActive && !collapsed);

  const handleCreateSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newThemeName.trim()) return;
    setCreatingTheme(true);
    try {
      const ok = await onCreateTheme(newThemeName.trim(), newThemeDesc.trim());
      if (ok) {
        setNewThemeName('');
        setNewThemeDesc('');
        setShowCreateForm(false);
      }
    } finally {
      setCreatingTheme(false);
    }
  };

  const handleEditSave = async (themeId: number) => {
    if (!editThemeName.trim()) return;
    const ok = await onSaveThemeEdit(themeId, editThemeName.trim(), editThemeDesc.trim());
    if (ok) {
      setEditingThemeId(null);
    }
  };

  const handleDeleteConfirm = async (themeId: number) => {
    await onDeleteTheme(themeId);
    setConfirmDeleteThemeId(null);
  };

  if (collapsed) {
    return (
      <aside className="w-11 shrink-0 border-r border-hairline bg-surface flex flex-col items-center py-3 gap-3">
        <button
          type="button"
          onClick={() => setCollapsed(false)}
          title="展开主题清单"
          aria-label="展开主题清单"
          className="p-1.5 rounded-lg text-ink-secondary hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
        >
          <PanelLeftOpen className="w-4 h-4" />
        </button>
        <span className="text-[11px] font-mono tabular-nums text-ink-muted">
          {themes.length}
        </span>
      </aside>
    );
  }

  return (
    <aside className="w-64 shrink-0 border-r border-hairline bg-surface flex flex-col h-full">
      {/* Market Switcher & Collapse Header */}
      <div className="p-3 border-b border-hairline space-y-2.5 shrink-0">
        <div className="flex items-center justify-between gap-2">
          <div
            className="flex-1 grid grid-cols-2 rounded-lg bg-subtle p-1"
            role="group"
            aria-label="切换题材市场"
          >
            <button
              type="button"
              onClick={() => onMarketChange('ashare')}
              className={`py-1 rounded-md text-xs transition-all cursor-pointer ${
                market === 'ashare'
                  ? 'bg-surface text-brand font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              A 股题材
            </button>
            <button
              type="button"
              onClick={() => onMarketChange('us')}
              className={`py-1 rounded-md text-xs transition-all cursor-pointer ${
                market === 'us'
                  ? 'bg-surface text-brand font-semibold shadow-xs'
                  : 'text-ink-secondary hover:text-ink font-medium'
              }`}
            >
              美股赛道
            </button>
          </div>

          <button
            type="button"
            onClick={() => setCollapsed(true)}
            title="收起主题清单"
            aria-label="收起主题清单"
            className="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-subtle transition-colors cursor-pointer"
          >
            <PanelLeftClose className="w-3.5 h-3.5" />
          </button>
        </div>

        <button
          type="button"
          onClick={() => setShowCreateForm((v) => !v)}
          className="w-full inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-lg text-xs font-semibold bg-brand hover:bg-brand-hover text-white transition-colors cursor-pointer"
        >
          <FolderPlus className="w-3.5 h-3.5" />
          新建{market === 'ashare' ? ' A 股' : '美股'}主题
        </button>

        <button
          type="button"
          onClick={onOpenImport}
          className="w-full inline-flex items-center justify-center gap-1.5 h-8 px-3 rounded-lg text-xs font-medium bg-surface hover:bg-row-hover text-ink-secondary hover:text-ink border border-control transition-colors cursor-pointer"
        >
          <Upload className="w-3.5 h-3.5" />
          标准格式导入（AI）
        </button>

        {showCreateForm && (
          <form onSubmit={handleCreateSubmit} className="rounded-lg bg-canvas p-2.5 space-y-2">
            <input
              type="text"
              placeholder={market === 'ashare' ? '主题名称（如：稳定币）' : '主题名称（如：量子计算）'}
              value={newThemeName}
              onChange={(e) => setNewThemeName(e.target.value)}
              autoFocus
              className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
            />
            <input
              type="text"
              placeholder="简要说明（可选）"
              value={newThemeDesc}
              onChange={(e) => setNewThemeDesc(e.target.value)}
              className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink placeholder:text-ink-muted focus:border-brand focus:outline-none"
            />
            <div className="flex items-center justify-end gap-1.5">
              <button
                type="button"
                onClick={() => setShowCreateForm(false)}
                className="px-2 py-1 rounded-lg text-[11px] text-ink-secondary hover:text-ink cursor-pointer"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={creatingTheme || !newThemeName.trim()}
                className="px-2.5 py-1 rounded-lg bg-brand hover:bg-brand-hover text-[11px] font-semibold text-white disabled:opacity-40 cursor-pointer"
              >
                {creatingTheme ? '创建中...' : '创建'}
              </button>
            </div>
          </form>
        )}
      </div>

      {/* Theme List */}
      <div ref={listRef} className="flex-1 overflow-y-auto p-2.5 space-y-1.5">
        {loadingThemes && themes.length === 0 ? (
          <div className="py-10 flex justify-center text-ink-muted">
            <Loader2 className="w-4 h-4 animate-spin" />
          </div>
        ) : themes.length === 0 ? (
          <div className="text-center py-10 px-4 text-xs text-ink-muted leading-relaxed">
            暂无{market === 'ashare' ? ' A 股' : '美股'}主题，点击上方按钮创建一个细分赛道。
          </div>
        ) : (
          themes.map((t) => {
            const active = t.id === selectedThemeId;
            const isEditing = editingThemeId === t.id;
            const isConfirmDelete = confirmDeleteThemeId === t.id;

            if (isEditing) {
              return (
                <div key={t.id} className="rounded-lg bg-brand-tint p-2.5 space-y-2">
                  <input
                    type="text"
                    value={editThemeName}
                    onChange={(e) => setEditThemeName(e.target.value)}
                    className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none"
                  />
                  <input
                    type="text"
                    placeholder="主题说明（可选）"
                    value={editThemeDesc}
                    onChange={(e) => setEditThemeDesc(e.target.value)}
                    className="h-8 w-full rounded-lg bg-surface border border-control px-2.5 text-xs text-ink focus:border-brand focus:outline-none"
                  />
                  <div className="flex justify-end gap-1.5">
                    <button
                      type="button"
                      onClick={() => setEditingThemeId(null)}
                      className="px-2 py-1 rounded-lg text-[11px] text-ink-secondary hover:text-ink cursor-pointer"
                    >
                      取消
                    </button>
                    <button
                      type="button"
                      onClick={() => void handleEditSave(t.id)}
                      className="px-2.5 py-1 rounded-lg bg-brand hover:bg-brand-hover text-[11px] font-medium text-white cursor-pointer"
                    >
                      保存
                    </button>
                  </div>
                </div>
              );
            }

            return (
              <div
                key={t.id}
                onClick={() => {
                  onSelectTheme(t.id);
                  setConfirmDeleteThemeId(null);
                }}
                className={`group relative rounded-lg px-3 py-2.5 cursor-pointer transition-colors overflow-hidden ${
                  active ? 'bg-brand-tint' : 'bg-transparent hover:bg-row-hover'
                } ${t.is_archived ? 'opacity-65' : ''}`}
              >
                {active && (
                  <span
                    className="absolute left-0 top-1.5 bottom-1.5 w-[3px] rounded-r bg-brand"
                    aria-hidden="true"
                  />
                )}

                <div className="flex items-center justify-between gap-2">
                  <div className="flex items-center gap-1.5 min-w-0">
                    <span
                      className={`text-xs truncate ${
                        active ? 'font-semibold text-ink' : 'font-medium text-ink'
                      }`}
                    >
                      {t.name}
                    </span>
                    {t.is_archived && (
                      <span className="text-[10px] px-1.5 py-0.5 rounded-full bg-subtle text-ink-muted shrink-0">
                        已归档
                      </span>
                    )}
                  </div>
                  <span
                    className={`text-[11px] font-mono tabular-nums px-1.5 py-0.5 rounded-md shrink-0 ${
                      active
                        ? 'bg-white/80 text-brand font-semibold'
                        : 'bg-subtle text-ink-secondary'
                    }`}
                  >
                    {t.stock_count}
                  </span>
                </div>

                {t.description && (
                  <p className="text-[11px] text-ink-secondary truncate mt-1">{t.description}</p>
                )}

                {/* Row Actions */}
                <div
                  className={`mt-2 pt-1.5 flex items-center justify-end gap-1 ${
                    active || isConfirmDelete
                      ? 'opacity-100'
                      : 'opacity-0 group-hover:opacity-100'
                  } transition-opacity`}
                  onClick={(e) => e.stopPropagation()}
                >
                  {isConfirmDelete ? (
                    <>
                      <span className="text-[10px] text-crimson font-medium mr-auto">
                        确认删除？
                      </span>
                      <button
                        type="button"
                        onClick={() => void handleDeleteConfirm(t.id)}
                        className="px-2 py-0.5 rounded-md bg-crimson hover:opacity-90 text-[10px] font-medium text-white cursor-pointer"
                      >
                        确定
                      </button>
                      <button
                        type="button"
                        onClick={() => setConfirmDeleteThemeId(null)}
                        className="px-2 py-0.5 rounded-md bg-surface border border-control text-[10px] text-ink-secondary cursor-pointer"
                      >
                        取消
                      </button>
                    </>
                  ) : (
                    <>
                      <button
                        type="button"
                        title="重命名 / 编辑说明"
                        onClick={() => {
                          setEditingThemeId(t.id);
                          setEditThemeName(t.name);
                          setEditThemeDesc(t.description);
                        }}
                        className="p-1 rounded-md text-ink-muted hover:text-ink hover:bg-white/80 cursor-pointer"
                      >
                        <Pencil className="w-3 h-3" />
                      </button>
                      <button
                        type="button"
                        title={t.is_archived ? '取消归档' : '归档主题'}
                        onClick={() => void onToggleArchive(t)}
                        className="p-1 rounded-md text-ink-muted hover:text-ochre hover:bg-white/80 cursor-pointer"
                      >
                        {t.is_archived ? (
                          <ArchiveRestore className="w-3 h-3" />
                        ) : (
                          <Archive className="w-3 h-3" />
                        )}
                      </button>
                      <button
                        type="button"
                        title="删除主题"
                        onClick={() => setConfirmDeleteThemeId(t.id)}
                        className="p-1 rounded-md text-ink-muted hover:text-crimson hover:bg-white/80 cursor-pointer"
                      >
                        <Trash2 className="w-3 h-3" />
                      </button>
                    </>
                  )}
                </div>
              </div>
            );
          })
        )}
      </div>

      {/* Footer Archive Toggle */}
      <div className="px-3.5 py-2.5 border-t border-hairline bg-surface shrink-0">
        <label className="inline-flex items-center gap-2 text-xs text-ink-secondary cursor-pointer">
          <input
            type="checkbox"
            checked={includeArchived}
            onChange={(e) => onIncludeArchivedChange(e.target.checked)}
            className="rounded border-control accent-brand cursor-pointer"
          />
          显示已归档主题
        </label>
      </div>
    </aside>
  );
};
