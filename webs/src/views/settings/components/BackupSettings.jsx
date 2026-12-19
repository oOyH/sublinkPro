import { useCallback, useEffect, useState } from 'react';
import Alert from '@mui/material/Alert';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import Card from '@mui/material/Card';
import CardContent from '@mui/material/CardContent';
import Chip from '@mui/material/Chip';
import CircularProgress from '@mui/material/CircularProgress';
import FormControlLabel from '@mui/material/FormControlLabel';
import IconButton from '@mui/material/IconButton';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import TextField from '@mui/material/TextField';
import Tooltip from '@mui/material/Tooltip';
import Typography from '@mui/material/Typography';
import useMediaQuery from '@mui/material/useMediaQuery';
import { useTheme } from '@mui/material/styles';

import BackupIcon from '@mui/icons-material/Backup';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import DownloadIcon from '@mui/icons-material/Download';
import RefreshIcon from '@mui/icons-material/Refresh';
import SaveIcon from '@mui/icons-material/Save';
import ScheduleIcon from '@mui/icons-material/Schedule';

import {
  createBackup,
  deleteBackup,
  downloadBackupFile,
  downloadInstantBackup,
  getBackupConfig,
  listBackups,
  saveBackupConfig
} from 'api/backup';
import useResolvedColorScheme from 'hooks/useResolvedColorScheme';
import { getReadableTextTokens, getSurfaceTokens } from 'themes/surfaceTokens';
import { withAlpha } from 'utils/colorUtils';

function formatFileSize(bytes) {
  if (!bytes || bytes <= 0) return '0 B';
  const units = ['B', 'KB', 'MB', 'GB'];
  let val = bytes;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  return `${val.toFixed(idx === 0 ? 0 : 2)} ${units[idx]}`;
}

function triggerBlobDownload(blobData, filename) {
  const blob = blobData instanceof Blob ? blobData : new Blob([blobData], { type: 'application/zip' });
  const url = window.URL.createObjectURL(blob);
  const link = document.createElement('a');
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  window.URL.revokeObjectURL(url);
}

export default function BackupSettings({ showMessage }) {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('sm'));
  const { isDark } = useResolvedColorScheme();
  const { palette, dialogSurface, mutedPanelSurface, nestedPanelSurface, panelBorder } = getSurfaceTokens(theme, isDark);
  const { primaryText, secondaryText } = getReadableTextTokens(theme, isDark);

  const [config, setConfig] = useState({
    enabled: false,
    cron_expr: '0 3 * * *',
    keep_count: 10
  });
  const [backups, setBackups] = useState([]);
  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [creating, setCreating] = useState(false);
  const [downloadingName, setDownloadingName] = useState('');
  const [deletingName, setDeletingName] = useState('');

  const fetchAll = useCallback(async () => {
    setLoading(true);
    try {
      const [cfgRes, listRes] = await Promise.all([getBackupConfig(), listBackups()]);
      if (cfgRes?.data) {
        setConfig({
          enabled: Boolean(cfgRes.data.enabled),
          cron_expr: cfgRes.data.cron_expr || '0 3 * * *',
          keep_count: cfgRes.data.keep_count || 10
        });
      }
      setBackups(Array.isArray(listRes?.data) ? listRes.data : []);
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '加载备份信息失败', 'error');
    } finally {
      setLoading(false);
    }
  }, [showMessage]);

  useEffect(() => {
    fetchAll();
  }, [fetchAll]);

  const handleSaveConfig = async () => {
    setSaving(true);
    try {
      const payload = {
        enabled: Boolean(config.enabled),
        cron_expr: (config.cron_expr || '').trim() || '0 3 * * *',
        keep_count: Math.max(1, Math.min(100, parseInt(config.keep_count, 10) || 10))
      };
      const res = await saveBackupConfig(payload);
      if (res?.data) {
        setConfig(res.data);
      }
      showMessage?.('定时备份配置已保存', 'success');
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '保存配置失败', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleCreateLocal = async () => {
    setCreating(true);
    try {
      await createBackup(config.keep_count);
      showMessage?.('已创建本地一致性备份快照', 'success');
      await fetchAll();
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '创建本地备份失败', 'error');
    } finally {
      setCreating(false);
    }
  };

  const handleInstantDownload = async () => {
    setDownloadingName('__instant__');
    try {
      const res = await downloadInstantBackup();
      triggerBlobDownload(res, 'sublink-pro-backup.zip');
      showMessage?.('已开始下载当前备份', 'success');
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '下载备份失败', 'error');
    } finally {
      setDownloadingName('');
    }
  };

  const handleDownloadFile = async (filename) => {
    setDownloadingName(filename);
    try {
      const res = await downloadBackupFile(filename);
      triggerBlobDownload(res, filename);
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '下载历史备份失败', 'error');
    } finally {
      setDownloadingName('');
    }
  };

  const handleDeleteFile = async (filename) => {
    setDeletingName(filename);
    try {
      await deleteBackup(filename);
      showMessage?.('已删除备份文件', 'success');
      setBackups((prev) => prev.filter((item) => item.filename !== filename));
    } catch (error) {
      showMessage?.(error?.response?.data?.msg || error?.message || '删除备份失败', 'error');
    } finally {
      setDeletingName('');
    }
  };

  const cardSx = {
    borderRadius: 2.5,
    bgcolor: dialogSurface,
    border: '1px solid',
    borderColor: panelBorder,
    boxShadow: 'none'
  };

  return (
    <Stack spacing={2.5}>
      <Card sx={cardSx}>
        <CardContent sx={{ p: { xs: 2, sm: 2.5 } }}>
          <Stack spacing={2}>
            <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1} flexWrap="wrap" useFlexGap>
              <Stack direction="row" alignItems="center" spacing={1}>
                <ScheduleIcon fontSize="small" sx={{ color: palette.primary.main }} />
                <Typography variant="h6" sx={{ color: primaryText }}>
                  定时自动备份
                </Typography>
              </Stack>
              <FormControlLabel
                sx={{ m: 0 }}
                control={
                  <Switch
                    checked={config.enabled}
                    onChange={(e) => setConfig((prev) => ({ ...prev, enabled: e.target.checked }))}
                  />
                }
                label={config.enabled ? '已启用' : '未启用'}
              />
            </Stack>

            <Typography variant="body2" sx={{ color: secondaryText }}>
              SQLite 模式下自动使用 <code>VACUUM INTO</code> 生成事务一致的单文件快照，不会包含临时 WAL/SHM 文件；超出保留份数后自动清理最早的备份。
            </Typography>

            <Stack direction={{ xs: 'column', sm: 'row' }} spacing={2}>
              <TextField
                label="Cron 表达式（5 位）"
                size="small"
                fullWidth
                value={config.cron_expr}
                onChange={(e) => setConfig((prev) => ({ ...prev, cron_expr: e.target.value }))}
                placeholder="0 3 * * *"
                helperText="例如：0 3 * * *（每天 03:00）、0 4 * * 0（每周日 04:00）"
              />
              <TextField
                label="最大保留份数"
                type="number"
                size="small"
                sx={{ minWidth: { sm: 180 } }}
                value={config.keep_count}
                onChange={(e) =>
                  setConfig((prev) => ({ ...prev, keep_count: Math.max(1, Math.min(100, parseInt(e.target.value, 10) || 1)) }))
                }
                inputProps={{ min: 1, max: 100 }}
                helperText="范围 1–100 份"
              />
            </Stack>

            <Box>
              <Button variant="contained" startIcon={<SaveIcon />} onClick={handleSaveConfig} disabled={saving}>
                {saving ? '保存中...' : '保存定时配置'}
              </Button>
            </Box>
          </Stack>
        </CardContent>
      </Card>

      <Card sx={cardSx}>
        <CardContent sx={{ p: { xs: 2, sm: 2.5 } }}>
          <Stack spacing={2}>
            <Stack
              direction={{ xs: 'column', sm: 'row' }}
              alignItems={{ xs: 'stretch', sm: 'center' }}
              justifyContent="space-between"
              spacing={1.25}
            >
              <Stack direction="row" alignItems="center" spacing={1}>
                <BackupIcon fontSize="small" sx={{ color: palette.primary.main }} />
                <Typography variant="h6" sx={{ color: primaryText }}>
                  本地历史备份
                </Typography>
                <Chip
                  size="small"
                  label={`${backups.length} 份`}
                  sx={{
                    bgcolor: withAlpha(palette.primary.main, isDark ? 0.18 : 0.08),
                    color: palette.primary.main,
                    fontWeight: 600
                  }}
                />
              </Stack>

              <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap>
                <Button
                  variant="contained"
                  size="small"
                  startIcon={<BackupIcon />}
                  onClick={handleCreateLocal}
                  disabled={creating}
                >
                  {creating ? '创建中...' : '创建本地快照'}
                </Button>
                <Button
                  variant="outlined"
                  size="small"
                  startIcon={<DownloadIcon />}
                  onClick={handleInstantDownload}
                  disabled={downloadingName === '__instant__'}
                >
                  {downloadingName === '__instant__' ? '打包中...' : '即时下载'}
                </Button>
                <Tooltip title="刷新列表">
                  <IconButton
                    size="small"
                    onClick={fetchAll}
                    disabled={loading}
                    sx={{
                      bgcolor: mutedPanelSurface,
                      border: '1px solid',
                      borderColor: panelBorder
                    }}
                  >
                    <RefreshIcon fontSize="small" />
                  </IconButton>
                </Tooltip>
              </Stack>
            </Stack>

            {loading ? (
              <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
                <CircularProgress size={28} />
              </Box>
            ) : backups.length === 0 ? (
              <Alert
                severity="info"
                variant="outlined"
                sx={{
                  bgcolor: withAlpha(palette.info.main, isDark ? 0.12 : 0.05),
                  borderColor: withAlpha(palette.info.main, isDark ? 0.3 : 0.18)
                }}
              >
                暂无本地历史备份，点击「创建本地快照」或开启定时自动备份即可生成。
              </Alert>
            ) : (
              <Stack spacing={1.25}>
                {backups.map((item) => (
                  <Stack
                    key={item.filename}
                    direction={isMobile ? 'column' : 'row'}
                    alignItems={isMobile ? 'stretch' : 'center'}
                    justifyContent="space-between"
                    spacing={1.25}
                    sx={{
                      p: 1.5,
                      borderRadius: 2,
                      bgcolor: nestedPanelSurface,
                      border: '1px solid',
                      borderColor: panelBorder
                    }}
                  >
                    <Box sx={{ minWidth: 0, flex: 1 }}>
                      <Typography variant="body2" fontWeight={600} noWrap sx={{ color: primaryText }}>
                        {item.filename}
                      </Typography>
                      <Typography variant="caption" sx={{ color: secondaryText }}>
                        大小 {formatFileSize(item.size)} · 创建于{' '}
                        {item.created_at ? new Date(item.created_at).toLocaleString() : '-'}
                      </Typography>
                    </Box>

                    <Stack direction="row" spacing={1} justifyContent={isMobile ? 'flex-end' : 'flex-start'}>
                      <Button
                        size="small"
                        variant="outlined"
                        startIcon={<DownloadIcon />}
                        onClick={() => handleDownloadFile(item.filename)}
                        disabled={downloadingName === item.filename}
                      >
                        下载
                      </Button>
                      <Button
                        size="small"
                        variant="outlined"
                        color="error"
                        startIcon={<DeleteOutlineIcon />}
                        onClick={() => handleDeleteFile(item.filename)}
                        disabled={deletingName === item.filename}
                      >
                        删除
                      </Button>
                    </Stack>
                  </Stack>
                ))}
              </Stack>
            )}
          </Stack>
        </CardContent>
      </Card>
    </Stack>
  );
}
