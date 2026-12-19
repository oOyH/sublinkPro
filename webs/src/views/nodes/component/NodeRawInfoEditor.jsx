import { useState, useEffect, useMemo } from 'react';
import PropTypes from 'prop-types';

// material-ui
import { useTheme } from '@mui/material/styles';
import useMediaQuery from '@mui/material/useMediaQuery';
import Accordion from '@mui/material/Accordion';
import AccordionSummary from '@mui/material/AccordionSummary';
import AccordionDetails from '@mui/material/AccordionDetails';
import Box from '@mui/material/Box';
import Button from '@mui/material/Button';
import CircularProgress from '@mui/material/CircularProgress';
import Divider from '@mui/material/Divider';
import FormControlLabel from '@mui/material/FormControlLabel';
import IconButton from '@mui/material/IconButton';
import MenuItem from '@mui/material/MenuItem';
import Stack from '@mui/material/Stack';
import Switch from '@mui/material/Switch';
import InputAdornment from '@mui/material/InputAdornment';
import TextField from '@mui/material/TextField';
import Typography from '@mui/material/Typography';
import Chip from '@mui/material/Chip';
import Alert from '@mui/material/Alert';

// icons
import ExpandMoreIcon from '@mui/icons-material/ExpandMore';
import SaveIcon from '@mui/icons-material/Save';
import RestoreIcon from '@mui/icons-material/Restore';
import EditIcon from '@mui/icons-material/Edit';
import VisibilityIcon from '@mui/icons-material/Visibility';
import VisibilityOffIcon from '@mui/icons-material/VisibilityOff';
import SettingsIcon from '@mui/icons-material/Settings';
import SecurityIcon from '@mui/icons-material/Security';
import NetworkCheckIcon from '@mui/icons-material/NetworkCheck';
import VpnKeyIcon from '@mui/icons-material/VpnKey';
import FilterListIcon from '@mui/icons-material/FilterList';
import useResolvedColorScheme from 'hooks/useResolvedColorScheme';

// api
import { parseNodeLink, updateNodeRawInfo } from '../../../api/nodes';
import { buildFieldMetaMap, getFieldGroupKey } from '../../../utils/protocolPresentation';
import { getNodeActionButtonSx, getNodeColorChipSx, getNodeFieldControlSx, getNodeThemeTokens } from '../nodeTheme';

/**
 * 字段分组配置
 * 用于将字段分组展示，提高可读性
 */
const FIELD_GROUPS = {
  basic: {
    label: '基础信息',
    icon: <SettingsIcon fontSize="small" />,
    // 匹配规则：字段名包含这些关键词
    keywords: ['Name', 'Ps', 'Server', 'Host', 'Add', 'Port', 'Hostname']
  },
  auth: {
    label: '认证信息',
    icon: <VpnKeyIcon fontSize="small" />,
    keywords: ['Password', 'Uuid', 'Id', 'Auth', 'Username']
  },
  transport: {
    label: '传输配置',
    icon: <NetworkCheckIcon fontSize="small" />,
    keywords: [
      'Net',
      'Type',
      'Path',
      'Encryption',
      'Cipher',
      'Method',
      'Obfs',
      'Obfsparam',
      'Protocol',
      'Protoparam',
      'Flow',
      'Mode',
      'ServiceName',
      'HeaderType',
      'Headers',
      'Extra',
      'MPort',
      'HopInterval'
    ]
  },
  tls: {
    label: 'TLS/安全',
    icon: <SecurityIcon fontSize="small" />,
    keywords: [
      'Tls',
      'Security',
      'Sni',
      'Ech',
      'Alpn',
      'Fp',
      'Fingerprint',
      'Pbk',
      'Sid',
      'SpiderX',
      'Mldsa65Verify',
      'SupportX25519MLKEM768',
      'Peer',
      'Insecure',
      'SkipCertVerify',
      'ClientFingerprint',
      'AllowInsecure'
    ]
  },
  advanced: {
    label: '高级配置',
    icon: <SettingsIcon fontSize="small" />,
    keywords: []
  }
};

/**
 * 获取字段显示标签
 */
const getFieldLabel = (fieldName, fieldMeta) => {
  // 优先使用元数据中的 label
  if (fieldMeta?.label) {
    return fieldMeta.label;
  }
  // 否则使用字段名的最后一部分
  return fieldName.split('.').pop();
};

/**
 * 渲染字段输入控件
 */
const FieldInput = ({ fieldName, fieldMeta, value, onChange, disabled, fieldSx }) => {
  const [showSecret, setShowSecret] = useState(false);
  const fieldType = fieldMeta?.type || 'string';
  const label = getFieldLabel(fieldName, fieldMeta);
  const placeholder = fieldMeta?.placeholder || '';
  const helperText = fieldMeta?.description || '';
  const multiline = fieldMeta?.multiline || String(value ?? '').length > 50;

  // 布尔类型使用开关
  if (fieldType === 'bool') {
    return (
      <FormControlLabel
        control={
          <Switch
            checked={value === true || value === 'true'}
            onChange={(e) => onChange(fieldName, e.target.checked)}
            disabled={disabled}
          />
        }
        label={label}
        sx={{ ml: 0 }}
      />
    );
  }

  // 数字类型
  if (fieldType === 'int') {
    return (
      <TextField
        label={label}
        type="number"
        value={value ?? ''}
        onChange={(e) => onChange(fieldName, e.target.value ? parseInt(e.target.value, 10) : '')}
        disabled={disabled}
        size="small"
        fullWidth
        variant="outlined"
        placeholder={placeholder}
        helperText={helperText}
        sx={fieldSx}
      />
    );
  }

  if (Array.isArray(fieldMeta?.options) && fieldMeta.options.length > 0) {
    const normalizedValue = value === null || value === undefined ? '' : String(value);
    const hasCustomValue = normalizedValue !== '' && !fieldMeta.options.includes(normalizedValue);
    return (
      <TextField
        label={label}
        value={normalizedValue}
        onChange={(e) => onChange(fieldName, e.target.value)}
        disabled={disabled}
        size="small"
        fullWidth
        variant="outlined"
        select
        SelectProps={{
          displayEmpty: true,
          MenuProps: {
            PaperProps: {
              sx: {
                borderRadius: 2,
                mt: 0.5
              }
            }
          }
        }}
        InputLabelProps={{ shrink: true }}
        helperText={helperText}
        sx={fieldSx}
      >
        <MenuItem value="">
          <Typography component="span" variant="body2" color="text.secondary">
            默认 / 未设置
          </Typography>
        </MenuItem>
        {hasCustomValue && <MenuItem value={normalizedValue}>{normalizedValue}</MenuItem>}
        {fieldMeta.options.map((option) => (
          <MenuItem key={option} value={option}>
            {option}
          </MenuItem>
        ))}
      </TextField>
    );
  }

  return (
    <TextField
      label={label}
      type={fieldMeta?.secret && !showSecret ? 'password' : 'text'}
      value={value ?? ''}
      onChange={(e) => onChange(fieldName, e.target.value)}
      disabled={disabled}
      size="small"
      fullWidth
      variant="outlined"
      placeholder={placeholder}
      helperText={helperText}
      multiline={multiline}
      maxRows={3}
      sx={fieldSx}
      InputProps={
        fieldMeta?.secret
          ? {
              endAdornment: (
                <InputAdornment position="end">
                  <IconButton edge="end" size="small" onClick={() => setShowSecret((prev) => !prev)} disabled={disabled}>
                    {showSecret ? <VisibilityOffIcon fontSize="small" /> : <VisibilityIcon fontSize="small" />}
                  </IconButton>
                </InputAdornment>
              )
            }
          : undefined
      }
    />
  );
};

FieldInput.propTypes = {
  fieldName: PropTypes.string.isRequired,
  fieldMeta: PropTypes.object,
  value: PropTypes.any,
  onChange: PropTypes.func.isRequired,
  disabled: PropTypes.bool,
  fieldSx: PropTypes.object
};

/**
 * 节点原始信息编辑器组件
 */
export default function NodeRawInfoEditor({ node, protocolMeta, onUpdate, showMessage }) {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('sm'));
  const { isDark } = useResolvedColorScheme();
  const tokens = getNodeThemeTokens(theme, isDark);
  const fieldControlSx = getNodeFieldControlSx(tokens);

  const [loading, setLoading] = useState(false);
  const [saving, setSaving] = useState(false);
  const [editMode, setEditMode] = useState(false);
  const [showConfiguredOnly, setShowConfiguredOnly] = useState(true);
  const [parsedInfo, setParsedInfo] = useState(null);
  const [editedFields, setEditedFields] = useState({});
  const [error, setError] = useState(null);
  const [expandedGroups, setExpandedGroups] = useState(['basic']);

  // 获取当前协议的元数据
  const currentProtocolMeta = useMemo(() => {
    if (!parsedInfo?.protocol || !protocolMeta) return null;
    return protocolMeta.find((p) => p.name === parsedInfo.protocol);
  }, [parsedInfo, protocolMeta]);

  // 创建字段元数据映射
  const fieldMetaMap = useMemo(() => {
    if (!currentProtocolMeta?.fields) return {};
    return buildFieldMetaMap(currentProtocolMeta.fields);
  }, [currentProtocolMeta]);

  // 统计未保存修改数量
  const dirtyCount = useMemo(() => {
    const original = parsedInfo?.fields || {};
    return Object.keys(editedFields).reduce((count, key) => {
      const prev = original[key] ?? '';
      const curr = editedFields[key] ?? '';
      return String(prev) !== String(curr) ? count + 1 : count;
    }, 0);
  }, [parsedInfo, editedFields]);

  // 解析节点链接
  useEffect(() => {
    if (!node?.Link) {
      setParsedInfo(null);
      return;
    }

    setLoading(true);
    setError(null);
    parseNodeLink(node.Link)
      .then((res) => {
        if (res.data) {
          setParsedInfo(res.data);
          setEditedFields(res.data.fields || {});
          setEditMode(false);
        }
      })
      .catch((err) => {
        console.error('解析节点失败:', err);
        setError('解析节点信息失败');
      })
      .finally(() => setLoading(false));
  }, [node?.Link]);

  // 仅在新节点解析完成后初始化默认展开分组，避免用户输入时反复重置手风琴展开状态
  useEffect(() => {
    const initialFields = parsedInfo?.fields;
    if (!initialFields || Object.keys(initialFields).length === 0) {
      return;
    }

    const autoExpanded = ['basic'];
    Object.keys(initialFields).forEach((fieldName) => {
      const groupKey = getFieldGroupKey(fieldName, fieldMetaMap[fieldName]);
      if (groupKey !== 'advanced' && !autoExpanded.includes(groupKey)) {
        autoExpanded.push(groupKey);
      }
    });
    setExpandedGroups(autoExpanded);
  }, [parsedInfo, fieldMetaMap]);

  const isFieldConfigured = (val) => {
    if (val === undefined || val === null || val === '') return false;
    if (Array.isArray(val)) return val.length > 0;
    return true;
  };

  const configuredFieldCount = useMemo(() => {
    return Object.values(editedFields).filter(isFieldConfigured).length;
  }, [editedFields]);

  // 按分组组织字段
  const groupedFields = useMemo(() => {
    if (!editedFields) return {};

    const groups = {
      basic: [],
      auth: [],
      transport: [],
      tls: [],
      advanced: [],
      other: []
    };

    Object.keys(editedFields).forEach((fieldName) => {
      if (showConfiguredOnly && !editMode && !isFieldConfigured(editedFields[fieldName])) {
        return;
      }
      const group = getFieldGroupKey(fieldName, fieldMetaMap[fieldName]);
      const targetGroup = groups[group] ? group : 'other';
      groups[targetGroup].push(fieldName);
    });

    // 移除空分组
    Object.keys(groups).forEach((key) => {
      if (groups[key].length === 0) {
        delete groups[key];
      }
    });

    return groups;
  }, [editedFields, fieldMetaMap, showConfiguredOnly, editMode]);

  // 处理字段值变更
  const handleFieldChange = (fieldName, value) => {
    setEditedFields((prev) => ({
      ...prev,
      [fieldName]: value
    }));
  };

  // 重置编辑
  const handleReset = () => {
    if (parsedInfo?.fields) {
      setEditedFields({ ...parsedInfo.fields });
    }
    setEditMode(false);
  };

  // 保存更改
  const handleSave = async () => {
    if (!node?.ID) return;

    setSaving(true);
    try {
      const res = await updateNodeRawInfo(node.ID, editedFields);
      if (res.data) {
        showMessage?.('保存成功', 'success');
        setEditMode(false);
        onUpdate?.();
      }
    } catch (err) {
      console.error('保存失败:', err);
      showMessage?.(err.response?.data?.msg || '保存失败', 'error');
    } finally {
      setSaving(false);
    }
  };

  // 切换分组展开状态
  const handleGroupToggle = (groupKey) => {
    setExpandedGroups((prev) => (prev.includes(groupKey) ? prev.filter((k) => k !== groupKey) : [...prev, groupKey]));
  };

  if (loading) {
    return (
      <Box sx={{ display: 'flex', justifyContent: 'center', py: 4 }}>
        <CircularProgress size={32} />
      </Box>
    );
  }

  if (error) {
    return <Alert severity="error">{error}</Alert>;
  }

  if (!parsedInfo) {
    return (
      <Typography variant="body2" color="text.secondary" sx={{ py: 2, textAlign: 'center' }}>
        无法解析节点信息
      </Typography>
    );
  }

  return (
    <Box>
      {/* 头部：协议类型、筛选切换与编辑按钮 */}
      <Stack direction="row" justifyContent="space-between" alignItems="center" flexWrap="wrap" useFlexGap spacing={1} sx={{ mb: 2 }}>
        <Stack direction="row" alignItems="center" spacing={1} flexWrap="wrap" useFlexGap>
          <Chip
            label={currentProtocolMeta?.label || parsedInfo.protocol}
            size="small"
            sx={getNodeColorChipSx(theme, tokens, currentProtocolMeta?.color || theme.palette.primary.main)}
          />
          <Typography variant="caption" color="text.secondary">
            已配置 {configuredFieldCount} / {Object.keys(editedFields).length} 项
          </Typography>
          {dirtyCount > 0 && (
            <Chip
              label={`${dirtyCount} 项未保存`}
              size="small"
              sx={getNodeColorChipSx(theme, tokens, theme.palette.warning.main)}
            />
          )}
        </Stack>

        <Stack direction="row" alignItems="center" spacing={0.75}>
          {!editMode && (
            <Button
              size="small"
              variant="text"
              startIcon={<FilterListIcon sx={{ fontSize: 16 }} />}
              onClick={() => setShowConfiguredOnly((prev) => !prev)}
              sx={{
                ...getNodeActionButtonSx(theme, tokens, showConfiguredOnly ? theme.palette.info.main : theme.palette.text.secondary),
                minHeight: 30,
                px: 1.25,
                fontSize: '0.75rem'
              }}
            >
              {showConfiguredOnly ? '仅看已配置' : '显示全部'}
            </Button>
          )}
          <Button
            size="small"
            variant={editMode ? 'contained' : 'outlined'}
            startIcon={editMode ? <VisibilityIcon sx={{ fontSize: 16 }} /> : <EditIcon sx={{ fontSize: 16 }} />}
            onClick={() => setEditMode((prev) => !prev)}
            sx={{
              ...getNodeActionButtonSx(theme, tokens, theme.palette.primary.main, { variant: editMode ? 'solid' : 'soft' }),
              minHeight: 30,
              px: 1.5,
              fontSize: '0.78rem'
            }}
          >
            {editMode ? '预览模式' : dirtyCount > 0 ? '继续编辑' : '编辑参数'}
          </Button>
        </Stack>
      </Stack>

      {/* 字段分组展示 */}
      {Object.keys(groupedFields).length === 0 ? (
        <Box
          sx={{
            py: 3,
            px: 2,
            textAlign: 'center',
            borderRadius: 2,
            border: '1px dashed',
            borderColor: tokens.softBorder,
            bgcolor: tokens.nestedPanelSurface
          }}
        >
          <Typography variant="body2" color="text.secondary" sx={{ mb: 1 }}>
            当前筛选条件下暂无已配置参数
          </Typography>
          <Button
            size="small"
            variant="outlined"
            onClick={() => setShowConfiguredOnly(false)}
            sx={getNodeActionButtonSx(theme, tokens, theme.palette.primary.main)}
          >
            查看全部参数
          </Button>
        </Box>
      ) : (
        Object.entries(groupedFields).map(([groupKey, fields]) => {
          const groupConfig = FIELD_GROUPS[groupKey] || { label: '其他配置', icon: <SettingsIcon fontSize="small" /> };

          return (
            <Accordion
              key={groupKey}
              expanded={expandedGroups.includes(groupKey)}
              onChange={() => handleGroupToggle(groupKey)}
              disableGutters
              elevation={0}
              sx={{
                bgcolor: tokens.nestedPanelSurface,
                '&:before': { display: 'none' },
                border: '1px solid',
                borderColor: tokens.softBorder,
                borderRadius: 2,
                mb: 1,
                overflow: 'hidden'
              }}
            >
              <AccordionSummary
                expandIcon={<ExpandMoreIcon />}
                sx={{
                  minHeight: 52,
                  bgcolor: tokens.toolbarSurface,
                  '&.Mui-expanded': {
                    minHeight: 52
                  },
                  '& .MuiAccordionSummary-content, & .MuiAccordionSummary-content.Mui-expanded': {
                    my: 1.25,
                    alignItems: 'center'
                  }
                }}
              >
                <Stack direction="row" alignItems="center" spacing={1}>
                  {groupConfig.icon}
                  <Typography variant="subtitle2" fontWeight={600}>
                    {groupConfig.label}
                  </Typography>
                  <Chip
                    label={fields.length}
                    size="small"
                    sx={{
                      height: 20,
                      fontSize: 11,
                      bgcolor: tokens.fieldSurface,
                      color: tokens.primaryText,
                      border: '1px solid',
                      borderColor: tokens.subtleBorder
                    }}
                  />
                </Stack>
              </AccordionSummary>
              <AccordionDetails sx={{ pt: 2.75, pb: 1.5 }}>
                <Stack
                  spacing={isMobile ? 2 : 1.5}
                  sx={{
                    '& > :first-of-type': {
                      mt: 0.5
                    }
                  }}
                >
                  {fields.map((fieldName) => (
                    <Box key={fieldName}>
                      <FieldInput
                        fieldName={fieldName}
                        fieldMeta={fieldMetaMap[fieldName]}
                        value={editedFields[fieldName]}
                        onChange={handleFieldChange}
                        disabled={!editMode}
                        fieldSx={fieldControlSx}
                      />
                    </Box>
                  ))}
                </Stack>
              </AccordionDetails>
            </Accordion>
          );
        })
      )}

      {/* 底部操作栏：编辑模式或存在未保存草稿时均可见 */}
      {(editMode || dirtyCount > 0) && (
        <>
          <Divider sx={{ my: 2 }} />
          <Stack direction="row" spacing={1} justifyContent="flex-end">
            <Button
              variant="outlined"
              startIcon={<RestoreIcon />}
              onClick={handleReset}
              disabled={saving || dirtyCount === 0}
              size={isMobile ? 'medium' : 'small'}
              sx={getNodeActionButtonSx(theme, tokens, theme.palette.text.secondary)}
            >
              放弃修改
            </Button>
            <Button
              variant="contained"
              startIcon={saving ? <CircularProgress size={16} color="inherit" /> : <SaveIcon />}
              onClick={handleSave}
              disabled={saving || dirtyCount === 0}
              size={isMobile ? 'medium' : 'small'}
              sx={getNodeActionButtonSx(theme, tokens, theme.palette.primary.main, { variant: 'solid' })}
            >
              {saving ? '保存中…' : dirtyCount > 0 ? `保存参数 (${dirtyCount})` : '保存参数'}
            </Button>
          </Stack>
        </>
      )}
    </Box>
  );
}

NodeRawInfoEditor.propTypes = {
  node: PropTypes.object, // 节点对象
  protocolMeta: PropTypes.array, // 协议元数据列表
  onUpdate: PropTypes.func, // 更新成功回调
  showMessage: PropTypes.func // 消息提示函数
};
