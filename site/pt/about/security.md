# Privacidade e segurança

## O que sai do seu servidor {#what-leaves-your-server}

Nada sobre você ou seus arquivos vai para o projeto: sem telemetria, sem conta, sem anúncios. O servidor em si só busca fora o seguinte:

| O quê | De quem | Como desativar |
|---|---|---|
| Se saiu uma versão nova, uma vez por dia | GitHub | *Administração → Servidor → Atualizações* ou `KEPT_UPDATE_URL=off` |
| Os programas para rostos, vídeos e PDFs, uma vez (não com Docker) | GitHub e PyPI | `KEPT_HELPERS=off` |
| Os modelos de reconhecimento facial, uma vez | GitHub | `KEPT_FACES=off` |
| Os modelos que leem texto nas fotos, uma vez, só se você ativar isso | Hugging Face | Deixe desativado: *Administração → Fotos e pesquisa* |
| Backups na nuvem ou trazer arquivos | O serviço que você escolher | Não configurar |

Seu navegador ou celular busca as imagens do [mapa](/use/photos#the-map) no OpenStreetMap e as imagens de satélite na Esri, depois que você autorizar.

## O que protege seus dados {#what-protects-it}

- As senhas são guardadas como hashes Argon2id, e tentativas de adivinhação são desaceleradas. Há [chaves de acesso e login em duas etapas](/use/signing-in).
- Em uma rede doméstica sem HTTPS, o aplicativo do celular e o programa do computador verificam se é mesmo o seu servidor que responde antes de enviar qualquer coisa. Em outra rede Wi-Fi, o aparelho de um desconhecido pode ter
  o mesmo endereço que o seu servidor tem em casa.
- O banco de dados é copiado antes de cada atualização, e um disco desconectado nunca é confundido com arquivos excluídos.
- As atualizações só são instaladas se estiverem assinadas com a chave do projeto.

## Como é verificado {#how-it-is-checked}

- **Por testes, todos eles antes de cada alteração**: mais de 3.800, para o servidor, o aplicativo web e o aplicativo Android. O código que protege arquivos e contas é quebrado de propósito, para ver se um teste percebe.
- **Atacando-o.** O login, os links, os uploads e o cofre têm testes que tentam quebrá-los, e [revisões](https://github.com/keptbox/keptbox/tree/main/docs/reviews) escritas.
- **Usando-o**, todos os dias, em um servidor doméstico real e em celulares reais.
- **Por você.** Todo o código é aberto, e você também pode consultar [os motivos de cada decisão](https://github.com/keptbox/keptbox/tree/main/docs/adr).

## O que depende de você {#what-is-up-to-you}

- **Arquivos comuns não são criptografados no disco do servidor.** Eles continuam sendo arquivos comuns, para que sejam sempre seus. Se o disco puder ser roubado, criptografe-o, e guarde os arquivos mais privados no [cofre](/use/vault).

O [modelo de ameaças](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md) explica quem pode atacar um servidor, o que impede esses ataques e onde não há proteção.

## Se você mantém um servidor {#if-you-run-a-server}

1. Não exponha o servidor na internet aberta sem HTTPS. O [Tailscale](/start/outside#tailscale-simplest-private) é o jeito seguro mais simples.
2. Ative o login em duas etapas para o administrador.
3. Mantenha um [backup](/run/backups) em outro lugar.
4. [Atualize](/run/updates) quando sair uma correção de segurança. O KeptBox avisa sobre elas no topo de todas as páginas.

## Encontrou uma falha? {#found-a-flaw}

Por favor, não abra uma issue pública. Use **Report a vulnerability** na [aba Security](https://github.com/keptbox/keptbox/security) do repositório. O arquivo [SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) explica o que esperar.
