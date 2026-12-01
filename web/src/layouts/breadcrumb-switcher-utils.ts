/** 切换应用时保留当前主 Tab（如 ?tab=builds），忽略与原应用强绑定的分页/筛选等参数；部署编辑器页回退到目标应用概览。 */
export function buildApplicationSwitchPath(
  projectId: string,
  applicationId: string,
  currentSearch: string,
  isEditorRoute: boolean,
): string {
  const base = `/projects/${projectId}/apps/${applicationId}`
  if (isEditorRoute)
    return base
  const tab = new URLSearchParams(currentSearch).get('tab')?.trim()
  return tab ? `${base}?tab=${encodeURIComponent(tab)}` : base
}

/** 切换项目空间时，若当前处于空间工作台分区则保留 ?tab=；若处于应用详情内部则回到目标项目空间默认视图。 */
export function buildProjectSwitchPath(
  projectId: string,
  currentSearch: string,
  isProjectWorkspaceRoute: boolean,
): string {
  const base = `/projects/${projectId}`
  if (!isProjectWorkspaceRoute)
    return base
  const tab = new URLSearchParams(currentSearch).get('tab')?.trim()
  return tab ? `${base}?tab=${encodeURIComponent(tab)}` : base
}
