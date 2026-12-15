import { useCallback, useEffect, useMemo, useState } from 'react'
import * as Avatar from '@radix-ui/react-avatar'
import {
  IconDots,
  IconEdit,
  IconEye,
  IconLock,
  IconLockOpen,
  IconPlus,
  IconSearch,
  IconShieldCheck,
  IconTrash,
  IconUser,
} from '@tabler/icons-react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import {
  ColumnDef,
  getCoreRowModel,
  PaginationState,
  SortingState,
  useReactTable,
} from '@tanstack/react-table'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'

import { UserItem } from '@/types/api'
import {
  createPasswordUser,
  deleteUser,
  resetUserPassword,
  setUserEnabled,
  updateUser,
  useRoleList,
  useUserList,
} from '@/lib/api'
import { formatDate } from '@/lib/utils'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from '@/components/ui/dialog'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { DeleteConfirmationDialog } from '@/components/delete-confirmation-dialog'
import { ResourceTableView } from '@/components/resource-table-view'

import { Action } from '../action-table'
import { Badge } from '../ui/badge'
import { FormField, FormSection } from './form-section'
import { UserPermissionsDialog } from './user-permissions-dialog'
import UserRoleAssignment from './user-role-assignment'

function userSubjectName(user: UserItem): string {
  return user.username || user.name || user.sub || String(user.id)
}

export function UserManagement() {
  const { t } = useTranslation()
  const queryClient = useQueryClient()
  const [pagination, setPagination] = useState<PaginationState>({
    pageIndex: 0,
    pageSize: 20,
  })
  const [sorting, setSorting] = useState<SortingState>([])
  const [searchQuery, setSearchQuery] = useState('')
  const [roleFilter, setRoleFilter] = useState('')
  const { data: roles = [] } = useRoleList()

  const sortParams = useMemo(() => {
    if (sorting.length === 0) {
      return { sortBy: '', sortOrder: '' }
    }
    const [primary] = sorting
    return {
      sortBy: primary.id,
      sortOrder: primary.desc ? 'desc' : 'asc',
    }
  }, [sorting])

  const { data, isLoading, error } = useUserList(
    pagination.pageIndex + 1,
    pagination.pageSize,
    searchQuery,
    sortParams.sortBy,
    sortParams.sortOrder,
    roleFilter
  )

  const getStatusBadge = useCallback(
    (user: UserItem) => {
      if (!user.enabled) {
        return (
          <Badge variant="secondary">{t('status.disabled', 'Disabled')}</Badge>
        )
      }
      return <Badge variant="default">{t('status.enabled', 'Enabled')}</Badge>
    },
    [t]
  )

  const handleToggleEnable = useCallback(
    async (u: UserItem) => {
      await setUserEnabled(u.id, !u.enabled)
      queryClient.invalidateQueries({ queryKey: ['user-list'] })
      toast.success(
        t('common.messages.updated', {
          resource: t('common.fields.user', 'User'),
          defaultValue: 'User updated',
        })
      )
    },
    [queryClient, t]
  )

  const actions = useMemo<Action<UserItem>[]>(() => {
    return [
      {
        label: (
          <>
            <IconEdit className="h-4 w-4" />
            {t('common.actions.edit', 'Edit')}
          </>
        ),
        onClick: (item) => setEditingUser(item),
      },
      {
        label: '-',
        dynamicLabel: (item) =>
          item.enabled ? (
            <>
              <IconLock className="h-4 w-4" />
              {t('common.actions.disable', 'Disable')}
            </>
          ) : (
            <>
              <IconLockOpen className="h-4 w-4" />
              {t('common.actions.enable', 'Enable')}
            </>
          ),
        onClick: (item) => handleToggleEnable(item),
      },
      {
        label: (
          <div className="inline-flex items-center gap-2 text-destructive">
            <IconTrash className="h-4 w-4" />
            {t('common.actions.delete', 'Delete')}
          </div>
        ),
        onClick: (item) => setDeletingUser(item),
      },
      {
        label: (
          <>
            <IconLock className="h-4 w-4" />
            {t('common.actions.resetPassword', 'Reset Password')}
          </>
        ),
        shouldDisable: (item) => item.provider !== 'password',
        onClick: (item) => handleResetPassword(item),
      },
      {
        label: (
          <>
            <IconEye className="h-4 w-4" />
            {t('rbac.userPermissions.viewAction', 'View Permissions')}
          </>
        ),
        onClick: (item) => setViewingPermissions(item),
      },
      {
        label: (
          <>
            <IconShieldCheck className="h-4 w-4" />
            {t('common.actions.assign', 'Assign')}
          </>
        ),
        onClick: (item) => {
          setAssigning(item)
        },
      },
    ]
  }, [handleToggleEnable, t])

  const [editingUser, setEditingUser] = useState<UserItem | null>(null)
  const [deletingUser, setDeletingUser] = useState<UserItem | null>(null)
  const [assigning, setAssigning] = useState<UserItem | null>(null)
  const [viewingPermissions, setViewingPermissions] = useState<UserItem | null>(
    null
  )
  const [showAddDialog, setShowAddDialog] = useState(false)

  const columns = useMemo<ColumnDef<UserItem>[]>(
    () => [
      {
        id: 'id',
        header: 'ID',
        enableSorting: true,
        accessorFn: (row) => row.id,
        cell: ({ getValue }) => (
          <div className="text-sm text-muted-foreground">
            {String(getValue())}
          </div>
        ),
      },
      {
        id: 'username',
        header: t('common.fields.username', 'Username'),
        enableSorting: false,
        accessorFn: (row) => row.username,
        cell: ({ row }) => (
          <div>
            <div className="flex items-center gap-3">
              <button
                type="button"
                onClick={() => setEditingUser(row.original)}
                aria-label={`${t('common.actions.edit', 'Edit')} ${t('common.fields.user', 'user')}`}
                className="p-0 bg-transparent border-0 inline-flex items-center"
              >
                <Avatar.Root className="inline-block">
                  {row.original.avatar_url ? (
                    <Avatar.Image
                      src={row.original.avatar_url}
                      alt={row.original.username}
                      className="h-8 w-8 rounded-full object-cover"
                    />
                  ) : (
                    <Avatar.Fallback className="h-8 w-8 rounded-full bg-muted-foreground text-white flex items-center justify-center">
                      {row.original.username
                        .split(' ')
                        .map((part) => part[0])
                        .join('')
                        .toUpperCase()
                        .slice(0, 2)}
                    </Avatar.Fallback>
                  )}
                </Avatar.Root>
              </button>
              <div className="flex flex-col min-w-0">
                <span className="font-medium truncate">
                  {row.original.username}
                </span>
                {row.original.name && (
                  <span className="text-sm text-muted-foreground truncate">
                    {row.original.name}
                  </span>
                )}
              </div>
            </div>
          </div>
        ),
      },
      {
        id: 'status',
        header: t('common.fields.status', 'Status'),
        enableSorting: false,
        cell: ({ row: { original: user } }) => (
          <div className="flex items-center gap-3">{getStatusBadge(user)}</div>
        ),
      },
      {
        id: 'provider',
        header: t('common.fields.provider', 'Provider'),
        accessorFn: (row) => row.provider || '-',
        enableSorting: false,
        cell: ({ getValue }) => (
          <div className="code">{String(getValue() || '-')}</div>
        ),
      },
      {
        id: 'mfa',
        header: t('common.fields.mfa', 'MFA'),
        enableSorting: true,
        accessorFn: (row) => (row.mfa_enabled ? 'enabled' : 'disabled'),
        cell: ({ row: { original: user } }) =>
          user.mfa_enabled ? (
            <span className="inline-flex items-center rounded-full bg-emerald-500/10 px-2 py-0.5 text-xs font-medium text-emerald-600">
              {t('common.status.enabled', 'Enabled')}
            </span>
          ) : (
            <span className="text-muted-foreground text-sm">-</span>
          ),
      },
      {
        id: 'createdAt',
        header: t('common.fields.createdAt', 'Created At'),
        enableSorting: true,
        accessorFn: (row) => row.createdAt,
        cell: ({ getValue }) => (
          <div className="text-sm text-muted-foreground">
            {formatDate(getValue() as string) || '-'}
          </div>
        ),
      },
      {
        id: 'lastLoginAt',
        header: t('common.fields.lastLoginAt', 'Last Login'),
        enableSorting: true,
        accessorFn: (row) => row.lastLoginAt ?? '',
        cell: ({
          row: {
            original: { lastLoginAt },
          },
        }) => (
          <div className="text-sm text-muted-foreground">
            {lastLoginAt ? formatDate(lastLoginAt) : '-'}
          </div>
        ),
      },
      {
        id: 'roles',
        header: t('common.fields.roles', 'Roles'),
        accessorFn: (row) => row.roles?.map((r) => r.name).join(', '),
        enableSorting: false,
        cell: ({ getValue }) => (
          <div className="text-sm text-muted-foreground">
            {String(getValue() || '-')}
          </div>
        ),
      },
    ],
    [getStatusBadge, t]
  )

  const tableColumns = useMemo<ColumnDef<UserItem>[]>(() => {
    const actionColumn: ColumnDef<UserItem> = {
      id: 'actions',
      header: t('common.fields.actions', 'Actions'),
      cell: ({ row }) => (
        <div className="text-right">
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <Button
                variant="ghost"
                size="sm"
                aria-label={t('common.fields.actions', 'Actions')}
                className="size-8"
              >
                <IconDots className="size-4" />
              </Button>
            </DropdownMenuTrigger>
            <DropdownMenuContent align="end">
              {actions.map((action, index) => (
                <DropdownMenuItem
                  key={index}
                  disabled={action.shouldDisable?.(row.original)}
                  onClick={() => action.onClick(row.original)}
                  className="gap-2"
                >
                  {action.dynamicLabel
                    ? action.dynamicLabel(row.original)
                    : action.label}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        </div>
      ),
    }
    return [...columns, actionColumn]
  }, [actions, columns, t])

  const table = useReactTable({
    data: data?.users ?? [],
    columns: tableColumns,
    getCoreRowModel: getCoreRowModel(),
    state: {
      pagination,
      sorting,
    },
    onPaginationChange: setPagination,
    onSortingChange: setSorting,
    manualPagination: true,
    manualSorting: true,
    pageCount: Math.ceil((data?.total ?? 0) / pagination.pageSize) || 0,
  })
  const [newUser, setNewUser] = useState({
    username: '',
    name: '',
    password: '',
  })
  const [showResetDialog, setShowResetDialog] = useState<UserItem | null>(null)
  const [resetPasswordValue, setResetPasswordValue] = useState('')

  const deleteMutation = useMutation({
    mutationFn: (id: number) => deleteUser(id),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['user-list'] })
      toast.success(
        t('common.messages.deleted', {
          resource: t('common.fields.user', 'User'),
          defaultValue: 'User deleted',
        })
      )
      setDeletingUser(null)
    },
    onError: (err: Error) => {
      toast.error(
        err.message ||
          t('common.messages.failedToDelete', {
            resource: t('common.fields.user', 'user'),
            defaultValue: 'Failed to delete user',
          })
      )
    },
  })

  const createMutation = useMutation({
    mutationFn: (data: { username: string; name?: string; password: string }) =>
      createPasswordUser(data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['user-list'] })
      toast.success(
        t('common.messages.created', {
          resource: t('common.fields.user', 'User'),
          defaultValue: 'User created',
        })
      )
      setShowAddDialog(false)
    },
    onError: (err: Error) => {
      toast.error(
        err.message ||
          t('common.messages.failedToCreate', {
            resource: t('common.fields.user', 'user'),
            defaultValue: 'Failed to create user',
          })
      )
    },
  })

  const resetPasswordMutation = useMutation({
    mutationFn: ({ id, password }: { id: number; password: string }) =>
      resetUserPassword(id, password),
    onSuccess: () => {
      toast.success(t('common.messages.passwordReset', 'Password reset'))
      setShowResetDialog(null)
    },
    onError: (err: Error) => {
      toast.error(
        err.message ||
          t('common.messages.failedToResetPassword', 'Failed to reset password')
      )
    },
  })

  const updateMutation = useMutation({
    mutationFn: ({ id, data }: { id: number; data: Partial<UserItem> }) =>
      updateUser(id, data),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ['user-list'] })
      toast.success(
        t('common.messages.updated', {
          resource: t('common.fields.user', 'User'),
          defaultValue: 'User updated',
        })
      )
      setEditingUser(null)
    },
    onError: (err: Error) => {
      toast.error(
        err.message ||
          t('common.messages.failedToUpdate', {
            resource: t('common.fields.user', 'user'),
            defaultValue: 'Failed to update user',
          })
      )
    },
  })

  const handleDelete = () => {
    if (!deletingUser) return
    deleteMutation.mutate(deletingUser.id)
  }

  const handleResetPassword = (u: UserItem) => {
    setShowResetDialog(u)
  }

  const handleCreateUser = (e: React.FormEvent) => {
    e.preventDefault()
    createMutation.mutate({
      username: newUser.username,
      name: newUser.name,
      password: newUser.password,
    })
  }

  const handleSubmit = (e: React.FormEvent) => {
    e.preventDefault()
    if (!editingUser) return
    updateMutation.mutate({
      id: editingUser.id,
      data: { name: editingUser.name, avatar_url: editingUser.avatar_url },
    })
  }

  useEffect(() => {
    setPagination((prev) => ({ ...prev, pageIndex: 0 }))
  }, [searchQuery, roleFilter, sorting])

  const emptyState = (() => {
    if (isLoading && !data) {
      return (
        <div className="flex items-center justify-center py-8">
          <div className="text-muted-foreground">
            {t('common.messages.loading', 'Loading...')}
          </div>
        </div>
      )
    }
    if (error) {
      return (
        <div className="flex items-center justify-center py-8">
          <div className="text-destructive">
            {t('common.messages.failedToLoad', {
              resource: t('common.fields.users', 'users'),
              defaultValue: 'Failed to load users',
            })}
          </div>
        </div>
      )
    }
    if (data && data.users.length === 0) {
      return (
        <div className="text-center py-8 text-muted-foreground">
          <IconUser className="h-12 w-12 mx-auto mb-4 opacity-50" />
          <p>
            {t('common.messages.noItemsFound', {
              resource: t('common.fields.users', 'users'),
              defaultValue: 'No users',
            })}
          </p>
          <p className="text-sm mt-1">
            {t('common.messages.noItemsFound', {
              resource: t('common.fields.users', 'users'),
              defaultValue: 'No users found',
            })}
          </p>
        </div>
      )
    }
    return null
  })()

  const totalRowCount = data?.total ?? 0
  const filteredRowCount = data?.users.length ?? 0

  return (
    <div>
      <Card>
        <CardHeader>
          <div className="flex items-center justify-between">
            <div>
              <CardTitle className="flex items-center gap-2">
                <IconUser className="h-5 w-5" />
                {t('common.fields.users', 'User Management')}
                {totalRowCount > 0 && (
                  <span className="text-muted-foreground text-xs font-normal tabular-nums">
                    {t('userManagement.summary', {
                      count: totalRowCount,
                      defaultValue: '{{count}} users',
                    })}
                  </span>
                )}
              </CardTitle>
              <p className="text-muted-foreground mt-1 text-sm">
                {t(
                  'userManagement.subtitle',
                  'Password users authenticate locally. OAuth users are created by their identity provider and appear here read-only.'
                )}
              </p>
            </div>
            <div className="flex items-center gap-3">
              <Select
                value={roleFilter || 'all'}
                onValueChange={(value) =>
                  setRoleFilter(value === 'all' ? '' : value)
                }
              >
                <SelectTrigger className="w-48">
                  <SelectValue
                    placeholder={t('common.values.allRoles', 'All roles')}
                  />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">
                    {t('common.values.allRoles', 'All roles')}
                  </SelectItem>
                  {roles.map((role) => (
                    <SelectItem key={role.id} value={role.name}>
                      {role.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
              <div className="relative">
                <IconSearch className="absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
                <Input
                  placeholder={t(
                    'common.placeholders.searchUsers',
                    'Search users...'
                  )}
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  className="pl-9 w-64"
                />
              </div>
              <Button onClick={() => setShowAddDialog(true)} className="gap-2">
                <IconPlus className="h-4 w-4" />
                {t('common.actions.add', 'Add')}{' '}
                {t('common.fields.passwordUser', 'Password User')}
              </Button>
            </div>
          </div>
        </CardHeader>
        <CardContent>
          <ResourceTableView
            table={table}
            columnCount={tableColumns.length}
            isLoading={isLoading}
            data={data?.users}
            allPageSize={totalRowCount}
            emptyState={emptyState}
            hasActiveFilters={Boolean(searchQuery) || Boolean(roleFilter)}
            filteredRowCount={filteredRowCount}
            totalRowCount={totalRowCount}
            searchQuery={searchQuery}
            pagination={pagination}
            setPagination={setPagination}
            maxBodyHeightClassName="max-h-[600px]"
          />
        </CardContent>
      </Card>

      {/* Edit Dialog */}
      <Dialog open={!!editingUser} onOpenChange={() => setEditingUser(null)}>
        <DialogContent className="sm:max-w-[520px]">
          <DialogHeader>
            <DialogTitle>
              {t('common.actions.edit', 'Edit')}{' '}
              {t('common.fields.user', 'User')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'userManagement.editDescription',
                'Only profile fields can be changed here. Use role assignment for permissions and reset password for credentials.'
              )}
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={handleSubmit} className="space-y-6">
            <FormSection
              title={t('userManagement.sections.account', 'Account')}
            >
              <FormField
                label={t('common.fields.username', 'Username')}
                htmlFor="edit-user-username"
                description={t(
                  'userManagement.usernameReadonly',
                  'The login identifier is immutable.'
                )}
              >
                <Input
                  id="edit-user-username"
                  value={editingUser?.username || ''}
                  className="font-mono"
                  disabled
                />
              </FormField>
            </FormSection>

            <FormSection
              title={t('userManagement.sections.profile', 'Profile')}
            >
              <FormField
                label={t('common.fields.name', 'Name')}
                htmlFor="edit-user-name"
              >
                <Input
                  id="edit-user-name"
                  value={editingUser?.name || ''}
                  onChange={(e) =>
                    setEditingUser({
                      ...(editingUser as UserItem),
                      name: e.target.value,
                    })
                  }
                />
              </FormField>
              <FormField
                label={t('common.fields.avatarUrl', 'Avatar URL')}
                htmlFor="edit-user-avatar"
                description={t(
                  'userManagement.avatarHint',
                  'Public image URL. Falls back to initials when empty.'
                )}
              >
                <Input
                  id="edit-user-avatar"
                  value={editingUser?.avatar_url || ''}
                  placeholder="https://"
                  onChange={(e) =>
                    setEditingUser({
                      ...(editingUser as UserItem),
                      avatar_url: e.target.value,
                    })
                  }
                />
              </FormField>
            </FormSection>

            <DialogFooter className="border-t pt-4">
              <Button type="submit">{t('common.actions.save', 'Save')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Role assignment dialog */}
      <UserRoleAssignment
        open={!!assigning}
        onOpenChange={(o) => {
          if (!o) setAssigning(null)
        }}
        subject={
          assigning
            ? { type: 'user', name: userSubjectName(assigning) }
            : undefined
        }
      />

      {/* Effective permissions dialog */}
      <UserPermissionsDialog
        open={!!viewingPermissions}
        onOpenChange={(o) => {
          if (!o) setViewingPermissions(null)
        }}
        user={viewingPermissions}
      />

      {/* Add Password User Dialog */}
      <Dialog open={showAddDialog} onOpenChange={() => setShowAddDialog(false)}>
        <DialogContent className="sm:max-w-[520px]">
          <DialogHeader>
            <DialogTitle>
              {t('common.actions.add', 'Add')}{' '}
              {t('common.fields.passwordUser', 'Password User')}
            </DialogTitle>
            <DialogDescription>
              {t(
                'userManagement.createDescription',
                'Creates a local account. Assign roles afterwards; with no roles the user can sign in but sees nothing.'
              )}
            </DialogDescription>
          </DialogHeader>
          <form onSubmit={handleCreateUser} className="space-y-6">
            <FormSection
              title={t('userManagement.sections.account', 'Account')}
            >
              <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                <FormField
                  label={t('common.fields.username', 'Username')}
                  htmlFor="new-user-username"
                  required
                >
                  <Input
                    id="new-user-username"
                    value={newUser.username}
                    autoComplete="off"
                    className="font-mono"
                    onChange={(e) =>
                      setNewUser({ ...newUser, username: e.target.value })
                    }
                  />
                </FormField>
                <FormField
                  label={t('common.fields.name', 'Name')}
                  htmlFor="new-user-name"
                >
                  <Input
                    id="new-user-name"
                    value={newUser.name}
                    onChange={(e) =>
                      setNewUser({ ...newUser, name: e.target.value })
                    }
                  />
                </FormField>
              </div>
            </FormSection>

            <FormSection
              title={t('userManagement.sections.credentials', 'Credentials')}
            >
              <FormField
                label={t('common.fields.password', 'Password')}
                htmlFor="new-user-password"
                required
                description={t(
                  'userManagement.passwordHint',
                  'Hand this off out of band and ask the user to rotate it after the first sign-in.'
                )}
              >
                <Input
                  id="new-user-password"
                  type="password"
                  autoComplete="new-password"
                  value={newUser.password}
                  onChange={(e) =>
                    setNewUser({ ...newUser, password: e.target.value })
                  }
                />
              </FormField>
            </FormSection>

            <DialogFooter className="border-t pt-4">
              <Button type="submit">
                {t('common.actions.create', 'Create')}
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Reset Password Dialog */}
      <Dialog
        open={!!showResetDialog}
        onOpenChange={() => setShowResetDialog(null)}
      >
        <DialogContent className="sm:max-w-[440px]">
          <DialogHeader>
            <DialogTitle>
              {t('common.actions.resetPassword', 'Reset Password')}
            </DialogTitle>
            <DialogDescription>
              {showResetDialog?.username}
              {' · '}
              {t(
                'userManagement.resetDescription',
                'The old password stops working immediately.'
              )}
            </DialogDescription>
          </DialogHeader>
          <form
            onSubmit={(e) => {
              e.preventDefault()
              if (showResetDialog)
                resetPasswordMutation.mutate({
                  id: showResetDialog.id,
                  password: resetPasswordValue,
                })
            }}
            className="space-y-4"
          >
            <FormField
              label={t('common.fields.password', 'Password')}
              htmlFor="reset-user-password"
              required
            >
              <Input
                id="reset-user-password"
                name="password"
                type="password"
                autoComplete="new-password"
                value={resetPasswordValue}
                onChange={(e) => setResetPasswordValue(e.target.value)}
              />
            </FormField>
            <DialogFooter className="border-t pt-4">
              <Button type="submit">{t('common.actions.save', 'Save')}</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>

      {/* Delete Confirmation */}
      <DeleteConfirmationDialog
        open={!!deletingUser}
        onOpenChange={() => setDeletingUser(null)}
        onConfirm={handleDelete}
        resourceName={deletingUser?.username || ''}
        resourceType="user"
      />
    </div>
  )
}

export default UserManagement
