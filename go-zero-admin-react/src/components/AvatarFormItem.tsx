import { Form } from 'antd';
import { useAuthStore } from '../stores/auth';
import { FileUploadButton } from './FileUploadButton';

interface Props {
  fileId?: number;
  previewUrl?: string;
  disabled?: boolean;
  onUploadingChange: (uploading: boolean) => void;
}

export function AvatarFormItem({ fileId, previewUrl, disabled, onUploadingChange }: Props) {
  const canUpload = useAuthStore(state => state.permissionsReady && state.permCodes.includes('sys:file:upload'));
  // 已有头像可单独解绑，不要求上传权限。关闭文件服务时接口会隐藏头像 ID。
  if (!canUpload && !fileId) return null;
  return <Form.Item className="field-full" name="avatar_file_id" label="头像"
    extra={canUpload ? '支持 PNG、JPEG、GIF，最大 10 MiB，保存后生效。' : '移除后保存生效。'}>
    <FileUploadButton scene="avatar" visibility="public" canUpload={canUpload} previewUrl={previewUrl}
      disabled={disabled} onUploadingChange={onUploadingChange} />
  </Form.Item>;
}
