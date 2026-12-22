import { useEffect, useState } from 'react';
import { Alert, Button, Drawer, Grid, Layout, Spin } from 'antd';
import { DashboardOutlined } from '@ant-design/icons';
import { Navigate, Outlet, useLocation, useNavigate } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { fetchMyMenus, fetchMyPermCodes } from '../api/auth';
import { fetchProfile } from '../api/profile';
import { fetchMyDepts } from '../api/dept';
import { useAuthStore } from '../stores/auth';
import { pageLinks } from '../router/registry';
import { getMenuAncestorKeys, toMenuItems } from './navigation';
import { getAccessiblePagePaths, isPageAccessible, pageMenuPath } from '../router/menuRoutes';
import { hiddenPageForPath } from '../router/hiddenPages';
import { switchDepartment } from '../utils/request';
import { QueryState } from '../components/QueryState';
import { AbnormalLoginNotice } from '../components/AbnormalLoginNotice';
import { BrandMark } from '../components/BrandMark';
import { WorkspaceHeader } from './WorkspaceHeader';
import { ResizableSidebar } from './ResizableSidebar';
import { WorkspaceMenu } from './WorkspaceMenu';
import { legacyPermCodesKey, queryKeys } from '../utils/queryKeys';

export default function BasicLayout() {
  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const screens = Grid.useBreakpoint();
  const isMobile = screens.lg === false;
  const navigate = useNavigate();
  const location = useLocation();
  const selectedDeptId = useAuthStore(state => state.selectedDeptId);
  const departmentVersion = useAuthStore(state => state.departmentVersion);
  const departments = useQuery({ queryKey: [queryKeys.myDepts], queryFn: fetchMyDepts });
  const departmentReady = departments.isSuccess && (selectedDeptId === null || departments.data.some(dept => dept.id === selectedDeptId));
  // 默认部门由服务端确定，可并行读取。显式部门先校验，页面和权限仍等部门加载成功。
  const canLoadWorkspace = departmentReady || (selectedDeptId === null && departments.isPending);
  const menus = useQuery({ queryKey: [queryKeys.myMenus], queryFn: fetchMyMenus, enabled: canLoadWorkspace });
  const profile = useQuery({ queryKey: [queryKeys.profile], queryFn: fetchProfile, enabled: canLoadWorkspace });
  const navigationData = menus.isSuccess && departmentReady ? menus.data : undefined;
  // 旧接口单独查询按钮码，随菜单一起失效。查询失败仍可查看已获授权的页面。
  const needsLegacyCodes = !!navigationData && navigationData.perm_codes === undefined;
  const legacyCodes = useQuery({ queryKey: legacyPermCodesKey, queryFn: fetchMyPermCodes, enabled: needsLegacyCodes, staleTime: 0 });
  const fallback = needsLegacyCodes && legacyCodes.isSuccess && legacyCodes.fetchStatus === 'idle' ? legacyCodes.data : undefined;
  const codes = departments.fetchStatus === 'idle' && menus.fetchStatus === 'idle' ? navigationData?.perm_codes ?? fallback : undefined;
  useEffect(() => {
    if (departments.isSuccess && selectedDeptId !== null && !departmentReady && useAuthStore.getState().departmentVersion === departmentVersion) {
      void switchDepartment(null).catch(() => undefined);
    }
  }, [departments.isSuccess, selectedDeptId, departmentReady, departmentVersion]);
  useEffect(() => {
    const auth = useAuthStore.getState();
    if (auth.departmentVersion !== departmentVersion) return;
    if (codes && auth.permCodes !== codes) auth.setPermCodes(codes);
    else if (!codes && auth.permissionsReady) auth.clearPermissions();
  }, [codes, menus.dataUpdatedAt, legacyCodes.dataUpdatedAt, departmentVersion]);
  const menuPath = pageMenuPath(location.pathname) ?? location.pathname;
  const title = hiddenPageForPath(location.pathname)?.title ?? pageLinks.find(page => page.path === location.pathname)?.title ?? '管理工作台';
  const accessiblePaths = getAccessiblePagePaths(navigationData?.list ?? []);
  const remoteItems = toMenuItems(navigationData?.list ?? []);
  const menuItems = [{ key: '/dashboard', label: '工作台', icon: <DashboardOutlined /> }, ...remoteItems.filter(item => item?.key !== '/dashboard')];
  const pageContent = departments.isError
    ? <QueryState error={departments.error} onRetry={() => departments.refetch()} />
    : !departmentReady || menus.isPending ? <Spin className="route-spinner" />
      : menus.isError ? <QueryState error={menus.error} onRetry={() => menus.refetch()} />
        : isPageAccessible(location.pathname, accessiblePaths) ? <Outlet /> : <Navigate to="/dashboard" replace />;
  // 异步菜单或路由祖先变化时重建初始展开状态，调宽和同目录跳转保留用户选择。
  const routeParentKeys = getMenuAncestorKeys(menuItems, menuPath) ?? [];
  const navigation = <>
    <div className="app-brand"><BrandMark /><span className="brand-copy"><strong>go-zero-admin</strong><span>管理控制台</span></span></div>
    <div className="navigation-caption">工作空间</div>
    <WorkspaceMenu key={JSON.stringify(routeParentKeys)} parentKeys={routeParentKeys}
      collapsed={!isMobile && collapsed} items={menuItems} pathname={menuPath}
      onClick={({ key }) => { if (key.startsWith('/')) { navigate(key); setMobileOpen(false); } }} />
  </>;
  return <Layout className="app-layout">
    {isMobile ? <Drawer open={mobileOpen} onClose={() => setMobileOpen(false)} placement="left" size={240}
      title="导航菜单" rootClassName="navigation-drawer">{navigation}</Drawer>
      : <ResizableSidebar collapsed={collapsed} onToggle={() => setCollapsed(!collapsed)}>{navigation}</ResizableSidebar>}
    <Layout className="app-workspace"><WorkspaceHeader title={title} name={profile.data?.nickname || profile.data?.username || '当前用户'}
      canLoadNotifications={canLoadWorkspace} canViewProfile={accessiblePaths.has('/sys/profile')}
      navigationOpen={isMobile ? mobileOpen : !collapsed} onToggle={() => isMobile ? setMobileOpen(!mobileOpen) : setCollapsed(!collapsed)} />
    <Layout.Content className="app-content">
      <div className="content-container">
      {needsLegacyCodes && legacyCodes.isError && <Alert className="integration-alert" type="warning" showIcon
        title="操作权限加载失败，管理写操作已隐藏。" action={<Button size="small" onClick={() => void legacyCodes.refetch()}>重试</Button>} />}
      <AbnormalLoginNotice enabled={departmentReady && menus.isSuccess} />
      {pageContent}
      </div>
    </Layout.Content></Layout>
  </Layout>;
}
