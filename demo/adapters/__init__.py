"""Adapter 注册表：把目标程序类型映射到具体 Adapter。"""
from .base import Adapter, CorrectnessContract, ParameterSchema
from .data_processor import DataProcessorAdapter
from .http_service import HttpServiceAdapter

ADAPTERS = {
    "data_processor": DataProcessorAdapter,
    "http_service": HttpServiceAdapter,
}


def create_adapter(name: str, project_root: str) -> Adapter:
    """根据名称创建 Adapter 实例。"""
    if name not in ADAPTERS:
        raise ValueError("未知目标程序：%s（可选：%s）" % (name, "、".join(ADAPTERS.keys())))
    return ADAPTERS[name](project_root)
