# aws-leftover

AWS アカウントの **消し忘れて料金がかかっていそうなリソース** を、全リージョン分まとめて読み取り、月額の目安が高い順に並べるツールです。Go の 1 バイナリで、CLI としても **MCP サーバー** としても動きます。

- **読み取り専用**: 呼ぶ API は Describe / List だけです。削除・停止・変更は一切しません（テストで保証しています）。
- **全リージョンを並行で調べる**: アカウントで有効なリージョンを自動で見つけて同時に調べます。
- **月額の目安で並べる**: NAT Gateway、EKS、ロードバランサーのように「置いておくだけでかかる」ものが上に来ます。
- **AI アシスタントから呼べる**: `aws-leftover mcp` で MCP サーバーになり、Claude などに「いま AWS でお金がかかってるものある？」と聞くだけで使えます。

> ハンズオンや検証のあとに「何か残ってないかな」を 10 秒で確かめるためのツールです。消すのは自分の目で確認してから、コンソールや IaC で行ってください。

## 既存ツールとの違い

| ツール | 消す | 料金の目安 | 対象 | MCP |
| --- | --- | --- | --- | --- |
| aws-nuke / cloud-nuke | 消す（それが目的） | なし | 非常に多い | なし |
| CleanCloud（Python） | 消さない | あり | 「無駄」中心（未使用の EBS、IP など） | 記載なし |
| aws-clutter（Python） | 消さない | あり | EBS と LB のみ | なし |
| **aws-leftover** | **消さない** | **あり** | 「無駄」に加え、動いていて課金中のもの（EC2、NAT、EKS、エンドポイントなど） | **stdio / HTTP** |

## インストール

```sh
go install github.com/Haradasn/aws-leftover/cmd/aws-leftover@latest
# またはソースから
go build -o aws-leftover ./cmd/aws-leftover
```

## 使い方（CLI）

認証情報は AWS SDK の通常の探し方（環境変数、`~/.aws/config`、SSO など）で読み込みます。

```sh
aws-leftover                              # 有効な全リージョンを調べて表で表示
aws-leftover --profile sandbox            # プロファイルを指定
aws-leftover --regions ap-northeast-1,us-east-1
aws-leftover --min-usd 5 --hide-free      # 月 $5 未満と、それ自体は無料のもの（停止中の EC2、スタック）を隠す
aws-leftover --checks nat-gateways,eks    # 調べる項目を絞る
aws-leftover --format json                # JSON で出力
aws-leftover checks                       # 調べる項目の一覧
```

出力例（テスト用のダミーデータ。列は一部省略）:

```
USD/MONTH  REGION          KIND                    ID          STATE         DETAIL           NOTE
73.00      ap-northeast-1  EKS Cluster             lab         ACTIVE        Kubernetes 1.31  control plane only; worker nodes appear as EC2 instances
32.85      ap-northeast-1  NAT Gateway             nat-1       available     vpc-1            plus data processing charges
18.25      ap-northeast-1  Classic Load Balancer   old-clb     -             0 instances      no registered instances
11.50      ap-northeast-1  RDS DB Instance         db-stop     stopped       db.t3.micro      stopped: storage is still billed, and RDS starts it again automatically after 7 days
8.00       ap-northeast-1  EBS Volume              vol-free    available     gp3 100GiB       not attached to any instance
3.65       ap-northeast-1  Elastic IP              eipalloc-1  unassociated  203.0.113.10     not associated with anything
?          ap-northeast-1  EC2 Instance            i-exotic    running       u-6tb1.metal     instance type not in the price table

Scanned 1 region(s): 16 finding(s), about $202.68/month in total.
By service: eks $73.00, ec2 $68.49, rds $26.21, elb $18.25, elbv2 $16.43, logs $0.30
```

権限がなくて調べられなかった項目は、止まらずに最後にまとめて表示します。

## 調べる項目と目安の単価

単価は **us-east-1 のオンデマンド定価のおおよその値** を内蔵しており、月 730 時間で換算します（東京など他のリージョンは少し高めです）。データ転送・リクエスト・LCU・IOPS などの従量部分や割引は含みません。正確な請求は Cost Explorer で確認してください。

| チェック名 | 対象 | 目安 |
| --- | --- | --- |
| `ec2-instances` | 起動中・停止中の EC2 | 主なファミリー（t2/t3/t4g/m5〜m7/c5〜c7/r5〜r7 など）の時間単価。表にない型は `?` |
| `ebs-volumes` | EBS ボリューム（未アタッチを明記） | gp3 $0.08/GB・月 など |
| `ebs-snapshots` | 自分のスナップショット | 元ボリュームサイズ × $0.05/GB・月（上限の目安） |
| `elastic-ips` | Elastic IP | $0.005/時（パブリック IPv4 はアタッチ有無にかかわらず課金） |
| `nat-gateways` | NAT Gateway | $0.045/時 |
| `vpc-endpoints` | インターフェース型 VPC エンドポイント | $0.01/時 × AZ 数（ゲートウェイ型は無料なので除外） |
| `elbv2` | ALB / NLB / GWLB | $0.0225/時（GWLB は $0.0125） |
| `elb-classic` | Classic Load Balancer | $0.025/時 |
| `rds` | RDS / Aurora インスタンス | クラスごとの時間単価 + ストレージ。停止中は 7 日で自動起動する旨を表示 |
| `eks` | EKS クラスター | $0.10/時（コントロールプレーン） |
| `logs` | データが残っている CloudWatch Logs | $0.03/GB・月。保持期間なしを明記 |
| `cloudformation` | CloudFormation スタック | 無料。何を消せばよいかの手がかりとして表示 |

## MCP サーバーとして使う

### Claude Code / Claude Desktop など（stdio、おすすめ）

手元の PC で動かすので、AWS の認証情報が外に出ません。

```sh
claude mcp add aws-leftover -- aws-leftover mcp --profile sandbox
```

Claude Desktop の場合は設定ファイルの `mcpServers` に追加します。

```json
{
  "mcpServers": {
    "aws-leftover": {
      "command": "aws-leftover",
      "args": ["mcp", "--profile", "sandbox"]
    }
  }
}
```

ツールは 2 つです。どちらも `readOnlyHint: true` を付けています。

- `scan_aws_cost_leftovers`: `regions`、`checks`、`min_monthly_usd`、`hide_free`、`max_findings`（既定 50）を受け取り、要約と高い順の一覧を返します。
- `list_checks`: 調べる項目の一覧を返します。

### Streamable HTTP

```sh
export AWS_LEFTOVER_TOKEN="$(openssl rand -hex 24)"
aws-leftover mcp --http 127.0.0.1:8765 --profile sandbox
```

- `Authorization: Bearer <AWS_LEFTOVER_TOKEN>` がないリクエストは 401 で断ります（16 文字以上が必須）。
- 既定ではループバックアドレスでしか待ち受けません。それ以外で待ち受けるには `--allow-remote` を明示する必要があります。

### Meta Muse など、クラウドで動く秘書アプリから使う場合

Meta の秘書アプリ「Muse」は、カスタムコネクタとして **公開インターネットから HTTPS で届くリモート MCP サーバー** をつなぐ仕組みだと紹介されています。Muse は Meta のクラウドから接続するため、手元の PC の stdio サーバーや localhost には届きません。認証は OAuth を前提とする説明と、ベアラートークンも使えるという説明があり、公式ドキュメントでの確認はまだです。

このツールをそこにつなぐには、AWS を読めるサーバーをインターネットに公開することになります。読み取り専用とはいえアカウントの中身が見えるため、次を満たせるときだけにしてください。

- 専用の IAM ロールに [examples/iam-policy.json](examples/iam-policy.json) の権限だけを付ける
- HTTPS の終端と認証（OAuth か長いトークン）を必ず付ける
- 使うときだけ立ち上げる

## IAM 権限

必要なのは [examples/iam-policy.json](examples/iam-policy.json) の読み取り権限だけです。AWS 管理ポリシーの `ReadOnlyAccess` でも動きます。

## 読み取り専用であることの保証

- AWS クライアントは `Describe*` / `List*` / `Get*` だけを持つ小さなインターフェース越しにしか使いません。書き込み系のメソッドを足すと `TestInterfacesAreReadOnly` が失敗します。
- さらに `TestNoWriteCallsInSource` が、ソース中に `Delete`・`Terminate`・`Stop`・`Modify` などで始まる呼び出しがないことを構文木で確かめます。

## 制限

- 料金は目安です。リージョン差、Savings Plans や RI、従量部分は反映しません。
- 対象は上の 12 項目です。SageMaker、OpenSearch、ElastiCache、Redshift などはまだ見ていません。
- Aurora のストレージと I/O、Aurora Serverless v2、ライセンス込みのエンジンは目安に含みません。

## 開発

```sh
go test -race ./...
```

テストはすべてモックの AWS クライアントで動き、実際の AWS には接続しません。

## ライセンス

MIT
