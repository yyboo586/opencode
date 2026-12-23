## 数据模型解析

```
Redis Key:  stream-test
   │
   └── Stream（值）
         ├── Entry 1（消息条目）
         │     ├── ID: "1789180419567-0"
         │     └── field-value 对：
         │           ├── field: "tom"
         │           └── value: "18"
         └── Entry 2 ...
```


## 常用命令

```bash
docker exec -it redis redis-cli -a "Test@1234"

MEMORY USAGE stream-name; # 查看Stream真实内存占用


XADD stream-test * name tom age 18
XRANGE stream-test - + COUNT 2
XREAD COUNT 2 BLOCK 500 STREAMS stream-test 0/$/id
```

