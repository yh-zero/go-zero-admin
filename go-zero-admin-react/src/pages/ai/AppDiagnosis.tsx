import { useState } from 'react';
import { Alert, Button, Descriptions, Form, Modal, Select, Space, Tag } from 'antd';
import { useQuery } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { testAiApp } from '../../api/ai';
import { fetchMyDepts } from '../../api/dept';
import type { AiOption, AiTestAppResp } from '../../api/types';
import { ActiveUserSelect, type ActiveUserChoice } from '../../components/ActiveUserSelect';
import { QueryState } from '../../components/QueryState';
import { queryKeys } from '../../utils/queryKeys';
import { errorHint } from './aiLabels';
import { useAiPages } from './useAiPages';
import styles from './ai.module.css';

interface Props {
  app: AiOption;
  onClose: () => void;
  onEdit?: () => void;
}
interface Member { user_id: number; dept_id: number }

const schemas: Record<AiTestAppResp['schema'], string> = {
  none: '无需同步表单', current: '与上游一致', changed: '上游表单已变更，请重新识别参数并保存',
  unsynced: '尚未同步，请在编辑应用时重新识别参数', unsupported: '暂不支持此表单，请检查上游字段类型和选项',
};

function AccessReport({ report }: { report: AiTestAppResp }) {
  if (!report.member_checked) return <Alert showIcon type="warning" title="未能确认成员权限，请核对成员和部门。" />;
  const checks = [
    ['工作台菜单及使用权限', report.menu], ['读取工作台', report.workspace],
    ['发送消息', report.stream], ['应用角色授权', report.visible],
  ] as const;
  const allowed = checks.every(([, pass]) => pass);
  return <Alert showIcon type={allowed ? 'success' : 'warning'}
    title={allowed ? '成员权限检查通过' : '请补齐成员在此部门缺少的权限'}
    description={<Space wrap>{checks.map(([label, pass]) =>
      <Tag key={label} color={pass ? 'success' : 'warning'}>{label} · {pass ? '通过' : '缺少'}</Tag>)}</Space>} />;
}

export function AppDiagnosis({ app, onClose, onEdit }: Props) {
  const { canTry, canReadUsers } = useAiPages();
  const departments = useQuery({ queryKey: [queryKeys.myDepts], queryFn: fetchMyDepts, enabled: canReadUsers });
  const [form] = Form.useForm<{ member?: ActiveUserChoice; dept_id?: number }>();
  const member = Form.useWatch('member', form);
  const deptId = Form.useWatch('dept_id', form);
  const [checked, setChecked] = useState<Member>();
  // POST 仅读取上游元数据。只有打开诊断和手动检查才发起请求。
  const diagnosis = useQuery({
    queryKey: [queryKeys.aiDiagnosis, app.id, checked],
    queryFn: () => testAiApp(app.id, { diagnose: true, ...checked }),
    networkMode: 'always',
    retry: false, gcTime: 0, staleTime: 0, refetchOnReconnect: false, refetchOnWindowFocus: false,
  });
  const checking = diagnosis.isFetching;
  const result = diagnosis.isSuccess && !checking ? diagnosis.data : undefined;
  const connected = result?.connection === 'ok';
  const syncNeeded = result?.schema === 'changed' || result?.schema === 'unsynced';
  const matching = checked && checked.user_id === member?.value && checked.dept_id === deptId;
  const check = (target?: Member) => {
    if (checking) return;
    if (target?.user_id === checked?.user_id && target?.dept_id === checked?.dept_id) void diagnosis.refetch();
    else setChecked(target);
  };
  return <Modal open title={'接入诊断 · ' + app.name} width={620} onCancel={onClose} footer={null}>
    <div className={styles.step}>
      <div className={styles.guide}>
        <span>仅读取配置和上游元数据，不调用模型或修改授权。</span>
        <Button size="small" disabled={checking} onClick={() => check()}>重新诊断</Button>
      </div>
      <QueryState isPending={checking} error={diagnosis.error} onRetry={() => check(matching ? checked : undefined)} />
      {result && !result.connection && <Alert type="warning" showIcon title="服务未返回诊断结果，请检查服务版本。" />}
      {result?.connection &&
        <Descriptions size="small" bordered column={1} items={[
          { key: 'connection', label: '平台连接', children: connected
            ? <Tag color="success">元数据可访问</Tag> : <><Tag color="error">{result.connection}</Tag>{errorHint(result.connection)}</> },
          { key: 'protocol', label: '接口协议', children: result.protocol || '未确认' },
          { key: 'schema', label: '参数定义', children: <>
            {!connected && result.schema === 'none' ? '未确认' : schemas[result.schema] || '未确认'}
            {syncNeeded && onEdit && <Button type="link" size="small" onClick={onEdit}>前往编辑</Button>}
          </> },
          { key: 'enabled', label: '应用状态', children: result.enabled ? '已启用' : '已停用，请核对配置后启用' },
          { key: 'granted', label: '角色授权', children: result.granted ? '已分配角色' : '仅超级管理员可用' },
        ]} />
      }
      <strong>成员权限预检</strong>
      {canReadUsers ? <>
        <Form form={form} layout="vertical" disabled={checking}
          onFinish={({ member, dept_id }) => {
            if (member && dept_id !== undefined) check({ user_id: member.value, dept_id });
          }}>
          <div className={styles.fields}>
            <Form.Item name="member" label="成员" rules={[{ required: true, message: '请选择成员' }]}>
              <ActiveUserSelect enabled cacheKey="ai-member-options" placeholder="输入用户名搜索成员" disabled={checking} />
            </Form.Item>
            <Form.Item name="dept_id" label="核对部门" rules={[{ required: true, message: '请选择核对部门' }]}>
              <Select loading={departments.isFetching} placeholder="选择成员使用工作台的部门" showSearch={{ optionFilterProp: 'label' }}
                options={[{ value: 0, label: '无部门' }, ...(departments.data ?? []).map(item => ({ value: item.id, label: item.name }))]} />
            </Form.Item>
          </div>
          <Button htmlType="submit" disabled={!departments.isSuccess || checking}>检查成员权限</Button>
        </Form>
        {matching && result?.connection && <AccessReport report={result} />}
      </> : <span>需要用户查询权限才能选择成员。</span>}
      {canTry && result?.enabled && connected && <div className={styles.guide}>
        <span>使用当前账号试用，实际发送可能产生费用。</span>
        <Link to={'/ai/chat?app_id=' + app.id}>前往工作台试用</Link>
      </div>}
    </div>
  </Modal>;
}
