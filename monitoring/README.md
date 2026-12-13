# Monitoramento no henzserver

O conversor expõe métricas em `:9090/metrics`, separadas do HTTP em
`127.0.0.1:8082` (o Caddy faz o proxy público). `METRICS_ADDR` altera o endereço
de escuta. A rede Docker `monitoring` deve conter somente serviços confiáveis:
o endpoint não tem autenticação.

## Instalação

Execute os comandos de instalação no servidor como root (`sudo -i`).
Copie este diretório para `/opt/monitoring`. Gere a senha antes de
iniciar a stack (não execute novamente para uma instalação existente):

```bash
cd /opt/monitoring
mkdir -p secrets
chmod 700 secrets
(umask 077; openssl rand -hex 24 > secrets/grafana_admin_password)
# Grafana executa como UID 472; o diretório pai continua restrito ao proprietário.
chmod 644 secrets/grafana_admin_password
docker compose config --quiet
docker compose run --rm -T --interactive=false --no-deps --entrypoint promtool prometheus check config /etc/prometheus/prometheus.yml
docker compose up -d
```

A stack cria a rede `monitoring`, persiste dados em volumes nomeados e provisiona
o datasource e o dashboard. Prometheus retém até 15 dias ou 5 GB de blocos;
WAL e outros arquivos podem consumir espaço adicional. As imagens estão fixadas
em versões: atualize-as deliberadamente ao fazer manutenção. Prometheus e Grafana
têm limites de 0,3 vCPU e 256 MiB/640 MiB de memória, respectivamente.

Publique a imagem do conversor pelo workflow existente (push em `main`) ou
construa uma imagem local no servidor. Antes de substituir o conversor:

```bash
cd /opt/converter
cp compose.yaml compose.before-monitoring.yaml
docker inspect converter --format '{{.Image}}' > image.before-monitoring
```

Copie `compose.prod.yaml` do repositório para `/opt/converter/compose.yaml`.
A imagem nova deve conter a instrumentação antes de recriar o serviço:

```bash
docker compose pull converter
docker compose up -d converter
```

Para uma imagem construída localmente, configure a propriedade `image` no Compose
implantado com a tag local e omita o comando `pull`. A porta 9090 do conversor
não é publicada. O Prometheus coleta `converter:9090` a cada 15 segundos.
`MONITORING_NETWORK` pode alterar o nome da rede, mas deve ser igual nas duas stacks.

## Caddy e Cloudflare Tunnel

Copie `grafana.caddy` para `/etc/caddy/apps/grafana.caddy`. A configuração existente
importa `/etc/caddy/apps/*.caddy` e atende o túnel em `127.0.0.1:8080`.

```bash
sudo caddy validate --config /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

No Cloudflare Tunnel, o hostname `grafana.henzmiguel.dev` deve apontar para
`http://127.0.0.1:8080`, preservando o Host original. O HTTPS é terminado no
Cloudflare; Caddy encaminha para Grafana em `127.0.0.1:3001`. A variável
`GRAFANA_ROOT_URL` controla a URL pública, por padrão
`https://grafana.henzmiguel.dev/`. Alterar o domínio também requer atualizar o
arquivo Caddy e o hostname do túnel. Prometheus continua acessível somente por SSH.

## Acesso e verificação

Na sua máquina:

```bash
ssh -L 3001:127.0.0.1:3001 -L 9090:127.0.0.1:9090 henz@henzserver
```

Abra https://grafana.henzmiguel.dev, usuário `admin`. O túnel SSH também permite
acesso direto de diagnóstico em http://localhost:3001. Consulte a senha no servidor com
`sudo cat /opt/monitoring/secrets/grafana_admin_password`. O dashboard aparece na pasta
Converter. O JSON em `grafana/dashboards/converter.json` também pode ser importado
manualmente, escolhendo a fonte Prometheus na variável `datasource`.

Em http://localhost:9090/targets confirme `converter` como UP. Faça uma conversão
válida e envie um arquivo inválido para verificar os contadores e logs. Uploads
rejeitados antes do FFmpeg aparecem somente nas métricas HTTP. Ausência de
amostras suficientes pode deixar os painéis de taxa/p95 vazios inicialmente.

```bash
curl -fsS 'http://127.0.0.1:9090/api/v1/query?query=up%7Bjob%3D%22converter%22%7D'
docker logs --tail 100 -f converter
docker compose -f /opt/monitoring/compose.yaml logs --tail 100
```

As três aplicações usam o driver Docker `local`, com rotação de 10 MB e três
arquivos por container. Reiniciar preserva logs; recriar ou remover containers
pode descartar os logs antigos. Não há Loki ou envio remoto de logs.

## Rollback

Restaure `/opt/converter/compose.before-monitoring.yaml`, substitua sua propriedade
`image` pelo identificador salvo em `image.before-monitoring`, e execute
`docker compose up -d --pull never converter`. Não remova a imagem anterior até
validar a implantação. A stack de monitoramento pode continuar ativa; para pará-la,
use `docker compose -f /opt/monitoring/compose.yaml down` sem `--volumes`.
