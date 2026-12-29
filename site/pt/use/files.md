# Arquivos

<Shot name="files" alt="Uma pasta em Meus arquivos" />

## Adicionar arquivos {#adding-files}

Arraste arquivos ou pastas para a página ou clique em **Enviar**. Um arquivo pode ter qualquer tamanho. Se a conexão cair, adicione o mesmo arquivo novamente e o envio continua de onde parou.

Se já houver um arquivo com esse nome, o KeptBox pergunta o que fazer. **Substituir** guarda o antigo como versão, e **Manter ambos** adiciona o novo com outro nome.

Arquivos copiados por outros meios para `files/<username>/`, na pasta de dados, também aparecem aqui.

## Trabalhar com eles {#working-with-them}

Clique com o botão direito em um arquivo ou pasta, ou clique nos três pontinhos, para ver tudo o que você pode fazer.

<Shot name="file-menu" alt="O menu de uma pasta" />

| Tecla | O que faz |
|---|---|
| Setas, Enter | Percorrer a lista, abrir |
| Espaço | Selecionar |
| Ctrl A | Selecionar tudo |
| Esc | Limpar a seleção |
| Ctrl C, Ctrl X, Ctrl V | Copiar, recortar e colar na próxima pasta que você abrir |
| Ctrl Z | Desfazer a última dessas ações |
| Delete | Mover para a lixeira |
| Shift Delete | Excluir para sempre, depois de perguntar |
| Ctrl K | Pesquisar |

No Mac, use ⌘ no lugar de Ctrl.

Uma cópia, ou um movimento para outro disco, pode levar um tempo. Uma barra mostra o andamento, e você pode parar por lá: o que ainda não terminou continua onde estava. Tudo segue acontecendo mesmo se você fechar a página ou o app.

## Visualizar arquivos {#looking-at-them}

Imagens, vídeos, músicas, PDFs, textos, arquivos zip e arquivos do Word, Excel e PowerPoint abrem no navegador. Eles são apenas exibidos, não editados: para alterar um documento, baixe-o ou abra-o via [WebDAV](/use/webdav).

Modelos 3D também abrem (`.glb`, `.gltf`, `.obj`, `.stl`): gire-os com o mouse ou o dedo, dê zoom e reproduza suas animações. Seu navegador é quem os desenha, então não
pesam no seu servidor. Deixe as imagens de um modelo na pasta onde ele as procura. Um arquivo `.blend` mostra a imagem pequena que o Blender salvou nele.

Os arquivos aparecem como folhas de papel. A cor varia conforme o tipo de arquivo. Em *Configurações → Aparência*, você escolhe o que aparece nas folhas, letras (PDF, XLS) ou símbolos, e como ficam suas pastas.

Uma nota Markdown (`.md`) é exibida formatada, inclusive uma escrita no Obsidian: suas imagens, tabelas, blocos de destaque e links para outras notas funcionam.

## Encontrar arquivos {#finding-them}

<Shot name="search" alt="Resultados da pesquisa por nome e dentro dos arquivos" />

A pesquisa busca nos nomes e dentro de arquivos de texto, arquivos Word e OpenDocument e PDFs que contêm texto. Uma página digitalizada ou uma foto é uma imagem: as palavras dela são encontradas depois que o administrador ativa [ler texto nas fotos](/run/faces#text-in-photos). Os acentos não importam: `cicek` encontra `çiçek`. Arquivos no [cofre](/use/vault) nunca são pesquisados pelo servidor, que não consegue lê-los.

## Para onde vai o espaço {#where-the-room-goes}

**Armazenamento**, no rodapé do menu, mostra suas maiores pastas e arquivos e ajuda você a fazer limpeza. O que você exclui continua contando até sair da lixeira.
