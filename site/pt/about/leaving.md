# Como sair

Você deve poder deixar de usar o KeptBox em qualquer dia sem perder nada. Não há nada para cancelar.

## Seus arquivos já estão lá {#your-files-are-already-there}

São arquivos comuns em pastas comuns, com seus próprios nomes, dentro de `files/<username>/` na pasta de dados. Pare o KeptBox e copie essa pasta para onde quiser. Não é preciso nenhum programa para lê-la.

## Sem acesso ao servidor {#without-access-to-the-server}

Em *Configurações → Arquivos → Exportar todos os meus arquivos*, você baixa tudo em um único arquivo zip.

## O que não vai junto {#what-does-not-come-along}

- **O cofre.** Os arquivos dele ficam criptografados no disco, então tire-os de lá antes: selecione-os no cofre e baixe-os ou escolha **Mover para Meus arquivos**.
- **Álbuns, nomes de pessoas, compartilhamentos e links** ficam no banco de dados, não nos arquivos. As fotos de um álbum continuam nas pastas delas.
- **Versões antigas e a lixeira** ficam em `.kept/` na pasta de dados, com nomes que só o KeptBox entende. Restaure o que você ainda precisar.

## Como remover {#removing-it}

Com Docker, execute `docker compose down` na pasta onde está o `compose.yml`. Com systemd, execute `sudo systemctl disable --now keptbox`. Nenhum dos dois mexe na pasta de dados. Exclua essa pasta por conta própria quando tiver certeza de que já está com seus arquivos.
