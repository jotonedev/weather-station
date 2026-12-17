import datetime

from google.protobuf import timestamp_pb2 as _timestamp_pb2
from google.protobuf.internal import enum_type_wrapper as _enum_type_wrapper
from google.protobuf import descriptor as _descriptor
from google.protobuf import message as _message
from collections.abc import Mapping as _Mapping
from typing import Any as _Any, ClassVar as _ClassVar, Optional as _Optional, Union as _Union

DESCRIPTOR: _descriptor.FileDescriptor

class ReadingStatus(int, metaclass=_enum_type_wrapper.EnumTypeWrapper):
    __slots__ = ()
    READING_STATUS_UNSPECIFIED: _ClassVar[ReadingStatus]
    READING_STATUS_OKAY: _ClassVar[ReadingStatus]
    READING_STATUS_DEGRADED: _ClassVar[ReadingStatus]
    READING_STATUS_OFFLINE: _ClassVar[ReadingStatus]
READING_STATUS_UNSPECIFIED: ReadingStatus
READING_STATUS_OKAY: ReadingStatus
READING_STATUS_DEGRADED: ReadingStatus
READING_STATUS_OFFLINE: ReadingStatus

class Reading(_message.Message):
    __slots__ = ("node_id", "timestamp", "wind_speed", "wind_angle", "raw_wind_speed", "raw_wind_angle", "temperature", "humidity", "pressure", "rain1h", "rain24h", "rain_rate", "pm1", "pm25", "pm10", "status", "wind_gust")
    NODE_ID_FIELD_NUMBER: _ClassVar[int]
    TIMESTAMP_FIELD_NUMBER: _ClassVar[int]
    WIND_SPEED_FIELD_NUMBER: _ClassVar[int]
    WIND_ANGLE_FIELD_NUMBER: _ClassVar[int]
    RAW_WIND_SPEED_FIELD_NUMBER: _ClassVar[int]
    RAW_WIND_ANGLE_FIELD_NUMBER: _ClassVar[int]
    TEMPERATURE_FIELD_NUMBER: _ClassVar[int]
    HUMIDITY_FIELD_NUMBER: _ClassVar[int]
    PRESSURE_FIELD_NUMBER: _ClassVar[int]
    RAIN1H_FIELD_NUMBER: _ClassVar[int]
    RAIN24H_FIELD_NUMBER: _ClassVar[int]
    RAIN_RATE_FIELD_NUMBER: _ClassVar[int]
    PM1_FIELD_NUMBER: _ClassVar[int]
    PM25_FIELD_NUMBER: _ClassVar[int]
    PM10_FIELD_NUMBER: _ClassVar[int]
    STATUS_FIELD_NUMBER: _ClassVar[int]
    WIND_GUST_FIELD_NUMBER: _ClassVar[int]
    node_id: str
    timestamp: _timestamp_pb2.Timestamp
    wind_speed: float
    wind_angle: float
    raw_wind_speed: float
    raw_wind_angle: float
    temperature: float
    humidity: float
    pressure: float
    rain1h: float
    rain24h: float
    rain_rate: float
    pm1: int
    pm25: int
    pm10: int
    status: ReadingStatus
    wind_gust: float
    def __init__(self, node_id: _Optional[str] = ..., timestamp: _Optional[_Union[datetime.datetime, _timestamp_pb2.Timestamp, _Mapping[_Any, _Any]]] = ..., wind_speed: _Optional[float] = ..., wind_angle: _Optional[float] = ..., raw_wind_speed: _Optional[float] = ..., raw_wind_angle: _Optional[float] = ..., temperature: _Optional[float] = ..., humidity: _Optional[float] = ..., pressure: _Optional[float] = ..., rain1h: _Optional[float] = ..., rain24h: _Optional[float] = ..., rain_rate: _Optional[float] = ..., pm1: _Optional[int] = ..., pm25: _Optional[int] = ..., pm10: _Optional[int] = ..., status: _Optional[_Union[ReadingStatus, str]] = ..., wind_gust: _Optional[float] = ...) -> None: ...
